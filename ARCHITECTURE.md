# Architecture Overview

## System Components

```
┌─────────────────────────────────────────────────────────────────┐
│                         CLIENT / API CALLS                      │
└─────────────────────────────────────────────────────────────────┘
                              │
                              │ POST /orders
                              ▼
┌─────────────────────────────────────────────────────────────────┐
│                      ORDER SERVICE (Go)                         │
│                          Port: 8080                             │
├─────────────────────────────────────────────────────────────────┤
│  ┌──────────────────────────────────────────────────────────┐  │
│  │  API Handler                                              │  │
│  └──────────────────────┬───────────────────────────────────┘  │
│                         │                                        │
│                         ▼                                        │
│  ┌──────────────────────────────────────────────────────────┐  │
│  │  BEGIN TRANSACTION                                        │  │
│  │  ├─ Insert into orders table                             │  │
│  │  └─ Insert into outbox table (event)                     │  │
│  │  COMMIT (Atomic!)                                         │  │
│  └──────────────────────────────────────────────────────────┘  │
│                                                                  │
│  ┌──────────────────────────────────────────────────────────┐  │
│  │  Outbox Publisher (Background Process)                    │  │
│  │  Runs every 5 seconds                                     │  │
│  │  ├─ SELECT * FROM outbox WHERE published = false         │  │
│  │  ├─ Publish events to RabbitMQ                           │  │
│  │  └─ UPDATE outbox SET published = true                   │  │
│  └──────────────────────────────────────────────────────────┘  │
└───────────────────────┬──────────────────────────────────────────┘
                        │
                        │ Publishes to RabbitMQ
                        ▼
         ┌─────────────────────────────┐
         │    PostgreSQL (Order DB)     │
         │        Port: 5432            │
         ├──────────────────────────────┤
         │  tables:                     │
         │  - orders                    │
         │  - outbox                    │
         └─────────────────────────────┘
                        │
                        │
                        ▼
┌─────────────────────────────────────────────────────────────────┐
│                       RABBITMQ                                  │
│                    Ports: 5672, 15672                           │
├─────────────────────────────────────────────────────────────────┤
│  Exchange: orders (type: topic)                                 │
│  Queue: shipping-queue                                          │
│  Routing Key: order.created                                     │
└───────────────────────┬─────────────────────────────────────────┘
                        │
                        │ Consumes from Queue
                        ▼
┌─────────────────────────────────────────────────────────────────┐
│                   SHIPPING SERVICE (Express)                    │
│                          Port: 3000                             │
├─────────────────────────────────────────────────────────────────┤
│  ┌──────────────────────────────────────────────────────────┐  │
│  │  RabbitMQ Consumer                                        │  │
│  └──────────────────────┬───────────────────────────────────┘  │
│                         │                                        │
│                         ▼                                        │
│  ┌──────────────────────────────────────────────────────────┐  │
│  │  BEGIN TRANSACTION                                        │  │
│  │  ├─ Check processed_events (idempotency)                 │  │
│  │  ├─ Insert into shipments table                          │  │
│  │  └─ Insert into processed_events table                   │  │
│  │  COMMIT (Atomic!)                                         │  │
│  │  ACK message to RabbitMQ                                  │  │
│  └──────────────────────────────────────────────────────────┘  │
│                                                                  │
│  ┌──────────────────────────────────────────────────────────┐  │
│  │  REST API                                                 │  │
│  │  GET /shipments                                           │  │
│  │  GET /shipments/order/:orderId                            │  │
│  └──────────────────────────────────────────────────────────┘  │
└───────────────────────┬──────────────────────────────────────────┘
                        │
                        ▼
         ┌─────────────────────────────┐
         │ PostgreSQL (Shipping DB)     │
         │        Port: 5433            │
         ├──────────────────────────────┤
         │  tables:                     │
         │  - shipments                 │
         │  - processed_events          │
         └─────────────────────────────┘
```

## Data Flow Sequence

### 1. Order Creation Flow

```
Client                Order Service         Order DB           Outbox Publisher      RabbitMQ
  │                         │                   │                     │                  │
  │  POST /orders          │                   │                     │                  │
  │───────────────────────>│                   │                     │                  │
  │                         │                   │                     │                  │
  │                         │  BEGIN            │                     │                  │
  │                         │──────────────────>│                     │                  │
  │                         │                   │                     │                  │
  │                         │  INSERT orders    │                     │                  │
  │                         │──────────────────>│                     │                  │
  │                         │                   │                     │                  │
  │                         │  INSERT outbox    │                     │                  │
  │                         │──────────────────>│                     │                  │
  │                         │                   │                     │                  │
  │                         │  COMMIT           │                     │                  │
  │                         │──────────────────>│                     │                  │
  │                         │                   │                     │                  │
  │  200 OK (order)        │                   │                     │                  │
  │<───────────────────────│                   │                     │                  │
  │                         │                   │                     │                  │
  │                         │                   │  SELECT unpublished │                  │
  │                         │                   │<────────────────────│                  │
  │                         │                   │                     │                  │
  │                         │                   │  events             │                  │
  │                         │                   │─────────────────────>                  │
  │                         │                   │                     │  PUBLISH         │
  │                         │                   │                     │─────────────────>│
  │                         │                   │                     │                  │
  │                         │                   │  UPDATE published   │                  │
  │                         │                   │<────────────────────│                  │
```

### 2. Shipment Creation Flow

```
RabbitMQ        Shipping Service      Shipping DB
   │                   │                   │
   │  CONSUME          │                   │
   │──────────────────>│                   │
   │                   │                   │
   │                   │  BEGIN            │
   │                   │──────────────────>│
   │                   │                   │
   │                   │  CHECK processed  │
   │                   │──────────────────>│
   │                   │                   │
   │                   │  not found        │
   │                   │<──────────────────│
   │                   │                   │
   │                   │  INSERT shipment  │
   │                   │──────────────────>│
   │                   │                   │
   │                   │  INSERT processed │
   │                   │──────────────────>│
   │                   │                   │
   │                   │  COMMIT           │
   │                   │──────────────────>│
   │                   │                   │
   │  ACK              │                   │
   │<──────────────────│                   │
```

## Key Patterns Implemented

### 1. Transactional Outbox Pattern
- **Problem**: Ensuring database changes and message publishing happen atomically
- **Solution**: Store events in an outbox table within the same transaction as business data
- **Benefit**: Guarantees at-least-once delivery without distributed transactions

### 2. Idempotent Consumer
- **Problem**: Messages might be delivered more than once
- **Solution**: Track processed event IDs in `processed_events` table
- **Benefit**: Safe to process the same event multiple times

### 3. Poll Publisher
- **Problem**: How to reliably publish events from the outbox
- **Solution**: Background process polls outbox table every 5 seconds
- **Benefit**: Simple, reliable, and works even if message broker is temporarily down

### 4. Event-Driven Architecture
- **Problem**: Tight coupling between services
- **Solution**: Services communicate via events through message broker
- **Benefit**: Loose coupling, independent scaling, fault tolerance

## Database Schemas

### Order Service Database (orderdb)

```sql
-- Business data
CREATE TABLE orders (
    id VARCHAR(36) PRIMARY KEY,
    customer_id VARCHAR(36) NOT NULL,
    product VARCHAR(255) NOT NULL,
    quantity INTEGER NOT NULL,
    status VARCHAR(50) NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Outbox for reliable event publishing
CREATE TABLE outbox (
    id VARCHAR(36) PRIMARY KEY,
    aggregate_id VARCHAR(36) NOT NULL,
    event_type VARCHAR(100) NOT NULL,
    payload TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    published BOOLEAN NOT NULL DEFAULT FALSE
);

CREATE INDEX idx_outbox_published ON outbox(published, created_at);
```

### Shipping Service Database (shippingdb)

```sql
-- Business data
CREATE TABLE shipments (
    id SERIAL PRIMARY KEY,
    order_id VARCHAR(36) NOT NULL,
    customer_id VARCHAR(36) NOT NULL,
    product VARCHAR(255) NOT NULL,
    quantity INTEGER NOT NULL,
    status VARCHAR(50) NOT NULL DEFAULT 'PENDING',
    tracking_number VARCHAR(100),
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- For idempotency
CREATE TABLE processed_events (
    event_id VARCHAR(36) PRIMARY KEY,
    processed_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_shipments_order_id ON shipments(order_id);
```

## Failure Scenarios & Handling

### Scenario 1: RabbitMQ is Down
- **What happens**: Events accumulate in outbox table
- **Recovery**: When RabbitMQ comes back, outbox publisher resumes publishing
- **Result**: No events lost

### Scenario 2: Shipping Service is Down
- **What happens**: Messages accumulate in RabbitMQ queue
- **Recovery**: When service restarts, it processes queued messages
- **Result**: No events lost

### Scenario 3: Database Transaction Fails
- **What happens**: Neither order nor outbox event is saved (rollback)
- **Recovery**: Client receives error and can retry
- **Result**: Consistency maintained

### Scenario 4: Event Published but Not Marked
- **What happens**: Power failure after publish but before UPDATE
- **Recovery**: Event will be republished (duplicate)
- **Result**: Idempotent consumer ignores duplicate

### Scenario 5: Network Partition
- **What happens**: Services can't communicate
- **Recovery**: When network recovers, queued messages are processed
- **Result**: Eventually consistent

## Performance Considerations

### Polling Interval
- Current: 5 seconds
- Lower interval = lower latency, higher database load
- Higher interval = higher latency, lower database load
- Alternative: Change Data Capture (CDC) for real-time publishing

### Batch Size
- Current: 100 events per poll
- Adjust based on throughput requirements
- Consider parallel publishing for high volume

### Database Indexes
- Critical for outbox queries: `idx_outbox_published`
- Critical for idempotency: primary key on `processed_events`

### Message Persistence
- RabbitMQ messages are persistent (DeliveryMode: Persistent)
- Survives broker restarts

## Monitoring & Observability

### Key Metrics to Monitor

1. **Outbox Lag**: Number of unpublished events
2. **Queue Depth**: Messages waiting in RabbitMQ
3. **Processing Time**: Time from order creation to shipment creation
4. **Error Rate**: Failed publications or processing
5. **Duplicate Rate**: How often idempotency check catches duplicates

### Log Correlation
- Use `order_id` to trace events across services
- Use `event_id` to track individual events

## Further Reading

- [Microservices Patterns by Chris Richardson](https://microservices.io/patterns/data/transactional-outbox.html)
- [Designing Data-Intensive Applications by Martin Kleppmann](https://dataintensive.net/)
- [RabbitMQ Documentation](https://www.rabbitmq.com/documentation.html)
