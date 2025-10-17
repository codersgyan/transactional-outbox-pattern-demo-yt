package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	amqp "github.com/rabbitmq/amqp091-go"
)

type Order struct {
	ID         string    `json:"id"`
	CustomerID string    `json:"customer_id"`
	Product    string    `json:"product"`
	Quantity   int       `json:"quantity"`
	Status     string    `json:"status"`
	CreatedAt  time.Time `json:"created_at"`
}

type OutboxEvent struct {
	ID          string    `json:"id"`
	AggregateID string    `json:"aggregate_id"`
	EventType   string    `json:"event_type"`
	Payload     string    `json:"payload"`
	CreatedAt   time.Time `json:"created_at"`
	Published   bool      `json:"published"`
}

type CreateOrderRequest struct {
	CustomerID string `json:"customer_id"`
	Product    string `json:"product"`
	Quantity   int    `json:"quantity"`
}

var (
	db         *sql.DB
	rabbitConn *amqp.Connection
	rabbitCh   *amqp.Channel
)

func main() {
	var err error

	// Database connection
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://postgres:postgres@localhost:5432/orderdb?sslmode=disable"
	}

	// Wait for database to be ready
	for i := 0; i < 30; i++ {
		db, err = sql.Open("postgres", dbURL)
		if err == nil {
			err = db.Ping()
			if err == nil {
				break
			}
		}
		log.Printf("Waiting for database... (attempt %d/30)", i+1)
		time.Sleep(2 * time.Second)
	}

	if err != nil {
		log.Fatal("Failed to connect to database after 30 attempts:", err)
	}
	defer db.Close()

	log.Println("Connected to database successfully")

	// Initialize database schema
	if err := initSchema(); err != nil {
		log.Fatal("Failed to initialize schema:", err)
	}

	// Connect to RabbitMQ
	rabbitURL := os.Getenv("RABBITMQ_URL")
	if rabbitURL == "" {
		rabbitURL = "amqp://guest:guest@localhost:5672/"
	}

	// Wait for RabbitMQ to be ready
	for i := 0; i < 30; i++ {
		rabbitConn, err = amqp.Dial(rabbitURL)
		if err == nil {
			break
		}
		log.Printf("Waiting for RabbitMQ... (attempt %d/30)", i+1)
		time.Sleep(2 * time.Second)
	}

	if err != nil {
		log.Fatal("Failed to connect to RabbitMQ after 30 attempts:", err)
	}
	defer rabbitConn.Close()

	rabbitCh, err = rabbitConn.Channel()
	if err != nil {
		log.Fatal("Failed to open RabbitMQ channel:", err)
	}
	defer rabbitCh.Close()

	// Declare exchange and queue
	err = rabbitCh.ExchangeDeclare(
		"orders", // name
		"topic",  // type
		true,     // durable
		false,    // auto-deleted
		false,    // internal
		false,    // no-wait
		nil,      // arguments
	)
	if err != nil {
		log.Fatal("Failed to declare exchange:", err)
	}

	log.Println("Connected to RabbitMQ successfully")

	// Start outbox publisher in background
	go startOutboxPublisher()

	// Setup HTTP routes
	http.HandleFunc("/orders", createOrderHandler)
	http.HandleFunc("/orders/direct", createOrderDirectHandler) // Problematic approach - for demo only

	http.HandleFunc("/health", healthHandler)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("Order Service starting on port %s...\n", port)
	if err := http.ListenAndServe(":"+port, nil); err != nil {
		log.Fatal(err)
	}
}

func initSchema() error {
	schema := `
	CREATE TABLE IF NOT EXISTS orders (
		id VARCHAR(36) PRIMARY KEY,
		customer_id VARCHAR(36) NOT NULL,
		product VARCHAR(255) NOT NULL,
		quantity INTEGER NOT NULL,
		status VARCHAR(50) NOT NULL,
		created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS outbox (
		id VARCHAR(36) PRIMARY KEY,
		aggregate_id VARCHAR(36) NOT NULL,
		event_type VARCHAR(100) NOT NULL,
		payload TEXT NOT NULL,
		created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
		published BOOLEAN NOT NULL DEFAULT FALSE
	);

	CREATE INDEX IF NOT EXISTS idx_outbox_published ON outbox(published, created_at);
	`

	_, err := db.Exec(schema)
	return err
}

func createOrderHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req CreateOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.CustomerID == "" || req.Product == "" || req.Quantity <= 0 {
		http.Error(w, "Invalid order data", http.StatusBadRequest)
		return
	}

	// Create order with outbox pattern
	order, err := createOrderWithOutbox(req)
	if err != nil {
		log.Printf("Error creating order: %v", err)
		http.Error(w, "Failed to create order", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(order)
}

func createOrderWithOutbox(req CreateOrderRequest) (*Order, error) {
	// Start transaction
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	// Create order
	order := &Order{
		ID:         uuid.New().String(),
		CustomerID: req.CustomerID,
		Product:    req.Product,
		Quantity:   req.Quantity,
		Status:     "PENDING",
		CreatedAt:  time.Now(),
	}

	_, err = tx.Exec(
		`INSERT INTO orders (id, customer_id, product, quantity, status, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		order.ID, order.CustomerID, order.Product, order.Quantity, order.Status, order.CreatedAt,
	)
	if err != nil {
		return nil, err
	}

	// Create outbox event
	eventPayload := map[string]interface{}{
		"order_id":    order.ID,
		"customer_id": order.CustomerID,
		"product":     order.Product,
		"quantity":    order.Quantity,
		"status":      order.Status,
		"created_at":  order.CreatedAt,
	}

	payloadJSON, err := json.Marshal(eventPayload)
	if err != nil {
		return nil, err
	}

	outboxEvent := &OutboxEvent{
		ID:          uuid.New().String(),
		AggregateID: order.ID,
		EventType:   "OrderCreated",
		Payload:     string(payloadJSON),
		CreatedAt:   time.Now(),
		Published:   false,
	}

	_, err = tx.Exec(
		`INSERT INTO outbox (id, aggregate_id, event_type, payload, created_at, published)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		outboxEvent.ID, outboxEvent.AggregateID, outboxEvent.EventType,
		outboxEvent.Payload, outboxEvent.CreatedAt, outboxEvent.Published,
	)
	if err != nil {
		return nil, err
	}

	// Commit transaction - both order and outbox event are saved atomically
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	log.Printf("Order created: %s, Outbox event created: %s", order.ID, outboxEvent.ID)
	return order, nil
}

// createOrderDirectHandler - PROBLEMATIC APPROACH (for demo purposes)
// This shows what happens when you publish directly to RabbitMQ without outbox pattern
// Problems:
// 1. If RabbitMQ publish fails after DB commit, order exists but no event sent
// 2. If DB commit fails after RabbitMQ publish, event sent but no order in DB
// 3. No retry mechanism if RabbitMQ is down
//
// Use query param ?simulate_failure=true to force a RabbitMQ error
func createOrderDirectHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req CreateOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	if req.CustomerID == "" || req.Product == "" || req.Quantity <= 0 {
		http.Error(w, "Invalid order data", http.StatusBadRequest)
		return
	}

	// Check if we should simulate failure
	simulateFailure := r.URL.Query().Get("simulate_failure") == "true"

	// Create order with direct RabbitMQ publish (PROBLEMATIC!)
	order, err := createOrderWithDirectPublish(req, simulateFailure)
	if err != nil {
		log.Printf("Error creating order (direct): %v", err)
		http.Error(w, "Failed to create order", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(order)
}

// createOrderWithDirectPublish - PROBLEMATIC APPROACH
// This demonstrates the issue: DB transaction and RabbitMQ publish are not atomic
func createOrderWithDirectPublish(req CreateOrderRequest, simulateFailure bool) (*Order, error) {
	// Start transaction
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	// Create order
	order := &Order{
		ID:         uuid.New().String(),
		CustomerID: req.CustomerID,
		Product:    req.Product,
		Quantity:   req.Quantity,
		Status:     "PENDING",
		CreatedAt:  time.Now(),
	}

	_, err = tx.Exec(
		`INSERT INTO orders (id, customer_id, product, quantity, status, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		order.ID, order.CustomerID, order.Product, order.Quantity, order.Status, order.CreatedAt,
	)
	if err != nil {
		return nil, err
	}

	// Commit transaction BEFORE publishing to RabbitMQ
	// PROBLEM: If commit succeeds but publish fails, order exists but no event!
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	log.Printf("Order created (direct): %s", order.ID)

	// Simulate RabbitMQ failure if requested
	if simulateFailure {
		log.Printf("ERROR: Order %s saved but simulating RabbitMQ publish failure!", order.ID)
		log.Printf("🚨 DEMO: This demonstrates the problem - order is in DB but NO event sent to RabbitMQ!")
		return order, nil // Order is saved but event not sent!
	}

	// Now try to publish directly to RabbitMQ
	// PROBLEM: This is AFTER the commit, so if this fails, we have inconsistency!
	eventPayload := map[string]interface{}{
		"order_id":    order.ID,
		"customer_id": order.CustomerID,
		"product":     order.Product,
		"quantity":    order.Quantity,
		"status":      order.Status,
		"created_at":  order.CreatedAt,
	}

	payloadJSON, err := json.Marshal(eventPayload)
	if err != nil {
		log.Printf("ERROR: Order %s saved but failed to marshal event: %v", order.ID, err)
		return order, nil // Order is saved but event not sent!
	}

	message := map[string]interface{}{
		"event_id":     uuid.New().String(),
		"event_type":   "OrderCreated",
		"aggregate_id": order.ID,
		"payload":      string(payloadJSON),
		"created_at":   time.Now(),
	}

	body, err := json.Marshal(message)
	if err != nil {
		log.Printf("ERROR: Order %s saved but failed to marshal message: %v", order.ID, err)
		return order, nil // Order is saved but event not sent!
	}

	// Try to publish - if RabbitMQ is down or this fails, order exists but no event!
	err = rabbitCh.PublishWithContext(
		context.Background(), // context
		"orders",             // exchange
		"order.created",      // routing key
		false,                // mandatory
		false,                // immediate
		amqp.Publishing{
			ContentType:  "application/json",
			Body:         body,
			DeliveryMode: amqp.Persistent,
		},
	)

	if err != nil {
		log.Printf("ERROR: Order %s saved but failed to publish to RabbitMQ: %v", order.ID, err)
		// Order is in database but event was NOT sent to RabbitMQ!
		// This is the PROBLEM with direct publishing!
		return order, nil // Return order even though event failed
	}

	log.Printf("Order %s published directly to RabbitMQ", order.ID)
	return order, nil
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "healthy"})
}

func startOutboxPublisher() {
	log.Println("Starting outbox publisher...")
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		if err := publishOutboxEvents(); err != nil {
			log.Printf("Error publishing outbox events: %v", err)
		}
	}
}

func publishOutboxEvents() error {
	// Fetch unpublished events
	rows, err := db.Query(`
		SELECT id, aggregate_id, event_type, payload, created_at
		FROM outbox
		WHERE published = false
		ORDER BY created_at
		LIMIT 100
	`)
	if err != nil {
		return err
	}
	defer rows.Close()

	var events []OutboxEvent
	for rows.Next() {
		var event OutboxEvent
		if err := rows.Scan(&event.ID, &event.AggregateID, &event.EventType, &event.Payload, &event.CreatedAt); err != nil {
			log.Printf("Error scanning outbox event: %v", err)
			continue
		}
		events = append(events, event)
	}

	if len(events) == 0 {
		return nil
	}

	log.Printf("Publishing %d outbox events...", len(events))

	// Publish each event to RabbitMQ
	for _, event := range events {
		if err := publishEventToRabbitMQ(event); err != nil {
			log.Printf("Failed to publish event %s: %v", event.ID, err)
			continue
		}

		// Mark as published
		_, err := db.Exec(`UPDATE outbox SET published = true WHERE id = $1`, event.ID)
		if err != nil {
			log.Printf("Failed to mark event %s as published: %v", event.ID, err)
		} else {
			log.Printf("Event published to RabbitMQ: %s (type: %s, order: %s)", event.ID, event.EventType, event.AggregateID)
		}
	}

	return nil
}

func publishEventToRabbitMQ(event OutboxEvent) error {
	message := map[string]interface{}{
		"event_id":     event.ID,
		"event_type":   event.EventType,
		"aggregate_id": event.AggregateID,
		"payload":      event.Payload,
		"created_at":   event.CreatedAt,
	}

	body, err := json.Marshal(message)
	if err != nil {
		return err
	}

	err = rabbitCh.PublishWithContext(
		context.Background(), // context
		"orders",             // exchange
		"order.created",      // routing key
		false,                // mandatory
		false,                // immediate
		amqp.Publishing{
			ContentType:  "application/json",
			Body:         body,
			DeliveryMode: amqp.Persistent,
		},
	)

	return err
}
