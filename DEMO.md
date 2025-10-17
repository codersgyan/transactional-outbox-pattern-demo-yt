# Outbox Pattern Demo Guide

This guide shows the difference between the **correct approach** (outbox pattern) and the **problematic approach** (direct publish).

## Two Endpoints Available

### 1. `/orders` - Safe Outbox Pattern ✅
Uses the transactional outbox pattern for reliable event delivery.

### 2. `/orders/direct` - Problematic Direct Publish ⚠️
Publishes directly to RabbitMQ after DB commit (for demo purposes only).

---

## Demo 1: Normal Operation (Both Work)

When RabbitMQ is running, both approaches seem to work fine:

### Test Outbox Pattern
```bash
curl -X POST http://localhost:8080/orders \
  -H "Content-Type: application/json" \
  -d '{"customer_id":"customer-001","product":"Laptop (Outbox)","quantity":1}'
```

### Test Direct Publish
```bash
curl -X POST http://localhost:8080/orders/direct \
  -H "Content-Type: application/json" \
  -d '{"customer_id":"customer-002","product":"Mouse (Direct)","quantity":1}'
```

### Check Results
```bash
# Wait 5-7 seconds for outbox publisher
sleep 7

# Both orders should have shipments
curl http://localhost:3000/shipments | python3 -m json.tool
```

**Result:** Both work fine when everything is healthy ✅

---

## Demo 2: Simulate RabbitMQ Failure (Shows the Problem!)

This demonstrates why the outbox pattern is needed.

### Step 1: Stop RabbitMQ
```bash
docker compose stop rabbitmq
```

### Step 2: Try Direct Publish (FAILS to send event)
```bash
curl -X POST http://localhost:8080/orders/direct \
  -H "Content-Type: application/json" \
  -d '{"customer_id":"customer-003","product":"Keyboard (Direct)","quantity":1}'
```

**Check logs:**
```bash
docker compose logs --tail=5 order-service
```

You'll see:
```
ERROR: Order <id> saved but failed to publish to RabbitMQ: ...
```

**The Problem:**
- Order is saved in database ✅
- But NO event sent to shipping service ❌
- **Data inconsistency!**

### Step 3: Try Outbox Pattern (STILL WORKS)
```bash
curl -X POST http://localhost:8080/orders \
  -H "Content-Type: application/json" \
  -d '{"customer_id":"customer-004","product":"Monitor (Outbox)","quantity":1}'
```

**Check logs:**
```bash
docker compose logs --tail=5 order-service
```

You'll see:
```
Order created: <id>, Outbox event created: <event-id>
```

**The Solution:**
- Order is saved in database ✅
- Event is saved in outbox table ✅
- **No inconsistency!** Event will be published when RabbitMQ is back

### Step 4: Restart RabbitMQ and Watch Recovery
```bash
docker compose start rabbitmq
```

Watch the logs:
```bash
docker compose logs -f order-service
```

**After ~5-10 seconds, you'll see:**
```
Publishing 1 outbox events...
Event published to RabbitMQ: <event-id> (type: OrderCreated, order: <id>)
```

### Step 5: Verify Shipments
```bash
# Wait a moment for shipping service to process
sleep 3

curl http://localhost:3000/shipments | python3 -m json.tool
```

**Result:**
- Orders with outbox pattern have shipments ✅
- Orders with direct publish (during RabbitMQ downtime) have NO shipments ❌

---

## Demo 3: Check Data Consistency

### Count orders vs shipments:

```bash
# Count all orders
curl -s http://localhost:8080/orders/list | python3 -c "import sys, json; print(f'Total orders: {len(json.load(sys.stdin))}')"

# Count all shipments
curl -s http://localhost:3000/shipments | python3 -c "import sys, json; print(f'Total shipments: {len(json.load(sys.stdin))}')"
```

**With Direct Publish:** Numbers don't match during failures ❌
**With Outbox Pattern:** Numbers always match (eventually) ✅

---

## Demo 4: Inspect Database

### Check Outbox Table
```bash
docker exec -it order-db psql -U postgres -d orderdb -c "SELECT id, event_type, published, created_at FROM outbox ORDER BY created_at DESC LIMIT 5;"
```

You can see:
- Events waiting to be published (`published = false`)
- Events successfully published (`published = true`)

### Check Orders Without Shipments (Direct Publish Failures)
```bash
# This would require a JOIN between services - shows the inconsistency!
docker exec -it order-db psql -U postgres -d orderdb -c "SELECT id, product, status FROM orders WHERE product LIKE '%Direct%';"

docker exec -it shipping-db psql -U postgres -d shippingdb -c "SELECT order_id, product FROM shipments WHERE product LIKE '%Direct%';"
```

Compare the results - you'll see orders without corresponding shipments if they were created during RabbitMQ downtime using direct publish!

---

## Key Differences Demonstrated

| Scenario | Direct Publish | Outbox Pattern |
|----------|---------------|----------------|
| RabbitMQ is UP | ✅ Works | ✅ Works |
| RabbitMQ is DOWN | ❌ Data inconsistency | ✅ Event saved, will retry |
| Failure between DB commit and publish | ❌ Lost events | ✅ Events in outbox |
| Automatic retry | ❌ No retry mechanism | ✅ Polls every 5 seconds |
| Guaranteed delivery | ❌ No guarantee | ✅ At-least-once delivery |

---

## Clean Up

```bash
# Stop all services
docker compose down

# Or reset everything
docker compose down -v
docker compose up --build
```

---

## Summary

**Direct Publish Problem:**
1. DB commits successfully
2. Then tries to publish to RabbitMQ
3. If publish fails → order exists but no event sent
4. **Data inconsistency with no recovery mechanism**

**Outbox Pattern Solution:**
1. DB transaction includes both order AND outbox event
2. Both saved atomically or both fail
3. Background publisher sends events from outbox
4. Retries automatically if RabbitMQ is down
5. **Guaranteed at-least-once delivery**

The outbox pattern ensures consistency between your database and message broker!
