# Transactional Outbox Pattern

A complete implementation of the Transactional Outbox Pattern using microservices architecture with Go, Express, PostgreSQL, and RabbitMQ.

## Architecture

This project demonstrates the Transactional Outbox Pattern with:

- **Order Service** (Go): Handles order creation and implements the outbox pattern
- **Shipping Service** (Express/Node.js): Consumes order events and creates shipments
- **PostgreSQL**: Two separate databases for each service
- **RabbitMQ**: Message broker for reliable event delivery

## What is the Transactional Outbox Pattern?

The Transactional Outbox Pattern ensures reliable event publishing in distributed systems by:

1. Storing events in an "outbox" table within the same database transaction as the business data
2. A separate process (outbox publisher) reads unpublished events and sends them to the message broker
3. Events are marked as published only after successful delivery

This guarantees **at-least-once delivery** and maintains consistency between the database and message broker.

## Project Structure

```
.
├── docker-compose.yml
├── order-service/
│   ├── main.go
│   ├── go.mod
│   ├── Dockerfile
│   └── .dockerignore
├── shipping-service/
│   ├── index.js
│   ├── package.json
│   ├── Dockerfile
│   └── .dockerignore
└── README.md
```

## Prerequisites

- Docker
- Docker Compose

## Getting Started

### 1. Start all services

```bash
docker-compose up --build
```

This will start:
- Order Service on port `8080`
- Shipping Service on port `3000`
- PostgreSQL (Order DB) on port `5432`
- PostgreSQL (Shipping DB) on port `5433`
- RabbitMQ on port `5672` (AMQP) and `15672` (Management UI)

### 2. Wait for services to be ready

Watch the logs until you see:
```
order-service     | Order Service starting on port 8080...
shipping-service  | Shipping Service listening on port 3000
shipping-service  | Connected to RabbitMQ, waiting for messages...
```

## Testing the Outbox Pattern

### 1. Create an order

```bash
curl -X POST http://localhost:8080/orders \
  -H "Content-Type: application/json" \
  -d '{
    "customer_id": "customer-123",
    "product": "Laptop",
    "quantity": 2
  }'
```

Response:
```json
{
  "id": "a1b2c3d4-...",
  "customer_id": "customer-123",
  "product": "Laptop",
  "quantity": 2,
  "status": "PENDING",
  "created_at": "2025-10-17T..."
}
```

### 2. List all orders

```bash
curl http://localhost:8080/orders/list
```

### 3. Check shipments

```bash
curl http://localhost:3000/shipments
```

Response:
```json
[
  {
    "id": 1,
    "order_id": "a1b2c3d4-...",
    "customer_id": "customer-123",
    "product": "Laptop",
    "quantity": 2,
    "status": "PROCESSING",
    "tracking_number": "SHIP-1729123456-XYZ123ABC",
    "created_at": "2025-10-17T...",
    "updated_at": "2025-10-17T..."
  }
]
```

### 4. Get shipment by order ID

```bash
curl http://localhost:3000/shipments/order/<order-id>
```

## How It Works

### Order Service Flow

1. **Create Order** - API receives order request
2. **Begin Transaction** - Database transaction starts
3. **Insert Order** - Order saved to `orders` table
4. **Insert Outbox Event** - Event saved to `outbox` table (same transaction)
5. **Commit Transaction** - Both order and event committed atomically
6. **Background Publisher** - Runs every 5 seconds
   - Fetches unpublished events from `outbox` table
   - Publishes events to RabbitMQ
   - Marks events as published

### Shipping Service Flow

1. **Consume Event** - Receives event from RabbitMQ queue
2. **Begin Transaction** - Database transaction starts
3. **Check Idempotency** - Check if event already processed
4. **Create Shipment** - Insert shipment record
5. **Mark Event Processed** - Store event ID to prevent duplicates
6. **Commit Transaction** - Both operations committed atomically
7. **Acknowledge Message** - Tell RabbitMQ message was processed

## Key Features

### Reliability
- **Atomic Operations**: Orders and events are saved in a single transaction
- **At-Least-Once Delivery**: Events are guaranteed to be delivered
- **Idempotent Processing**: Duplicate events are safely ignored

### Observability
- Detailed logging in both services
- RabbitMQ Management UI at http://localhost:15672 (guest/guest)
- Database inspection through standard PostgreSQL tools

### Resilience
- Automatic retry logic for database and RabbitMQ connections
- Health check endpoints for monitoring
- Services restart automatically on failure

## Accessing RabbitMQ Management

1. Open http://localhost:15672 in your browser
2. Login with credentials: `guest` / `guest`
3. Check the "Queues" tab to see `shipping-queue`
4. View exchange bindings under "Exchanges" → `orders`

## Database Inspection

### Order Database

```bash
docker exec -it order-db psql -U postgres -d orderdb
```

```sql
-- View orders
SELECT * FROM orders;

-- View outbox events
SELECT * FROM outbox;

-- View unpublished events
SELECT * FROM outbox WHERE published = false;
```

### Shipping Database

```bash
docker exec -it shipping-db psql -U postgres -d shippingdb
```

```sql
-- View shipments
SELECT * FROM shipments;

-- View processed events
SELECT * FROM processed_events;
```

## Monitoring Logs

### All services
```bash
docker-compose logs -f
```

### Order service only
```bash
docker-compose logs -f order-service
```

### Shipping service only
```bash
docker-compose logs -f shipping-service
```

## Stopping Services

```bash
docker-compose down
```

To remove volumes as well:
```bash
docker-compose down -v
```

## Common Issues

### Services not connecting
- Wait a bit longer - services have retry logic (30 attempts)
- Check if all containers are running: `docker-compose ps`
- Inspect logs: `docker-compose logs`

### Events not being published
- Check outbox publisher logs: `docker-compose logs -f order-service`
- Verify RabbitMQ is running: `docker-compose ps rabbitmq`
- Check outbox table: `SELECT * FROM outbox WHERE published = false;`

### Shipments not created
- Check shipping service logs: `docker-compose logs -f shipping-service`
- Verify RabbitMQ queue has messages via management UI
- Check if shipping-db is running: `docker-compose ps shipping-db`

## Architecture Benefits

1. **Consistency**: Database and message broker stay in sync
2. **Reliability**: No lost events even if message broker is down
3. **Decoupling**: Services are loosely coupled via events
4. **Scalability**: Each service can scale independently
5. **Fault Tolerance**: System continues working even with temporary failures

## Further Enhancements

- Add dead letter queues for failed message processing
- Implement event versioning for backward compatibility
- Add distributed tracing (OpenTelemetry)
- Implement event replay mechanism
- Add metrics and monitoring (Prometheus/Grafana)
- Implement circuit breakers
- Add API Gateway
- Implement SAGA pattern for distributed transactions

## License

MIT
