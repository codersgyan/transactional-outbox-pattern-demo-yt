# Quick Start Guide

Get the Transactional Outbox Pattern demo running in under 5 minutes!

## Step 1: Start Services (1 minute)

```bash
docker-compose up --build
```

Wait for these messages in the logs:
```
order-service     | Order Service starting on port 8080...
shipping-service  | Shipping Service listening on port 3000
shipping-service  | Connected to RabbitMQ, waiting for messages...
```

## Step 2: Run the Test Script (3 minutes)

Open a new terminal and run:

```bash
./test.sh
```

This interactive script will:
- Check service health
- Create 3 sample orders
- Wait for events to be published
- Show the created shipments

## Step 3: Explore

### Create a custom order

```bash
curl -X POST http://localhost:8080/orders \
  -H "Content-Type: application/json" \
  -d '{
    "customer_id": "customer-999",
    "product": "Gaming Monitor",
    "quantity": 1
  }'
```

### Check if shipment was created (wait ~5 seconds)

```bash
curl http://localhost:3000/shipments
```

### View RabbitMQ Management UI

Open http://localhost:15672 in your browser
- Username: `guest`
- Password: `guest`

## Using Makefile Commands

```bash
make help              # Show all commands
make up                # Start services
make test-order        # Create a test order
make test-orders       # List all orders
make test-shipments    # List all shipments
make logs              # View logs
make down              # Stop services
make clean             # Stop and remove all data
```

## What's Happening Behind the Scenes?

1. **Order Created** → Saved to `orders` table + `outbox` table (atomic transaction)
2. **Outbox Publisher** → Reads `outbox` table every 5 seconds
3. **Publish to RabbitMQ** → Sends event to `orders` exchange
4. **Shipping Service** → Consumes event from RabbitMQ queue
5. **Shipment Created** → Saved to `shipments` table (idempotent)

## Next Steps

- Read the full [README.md](README.md) for detailed documentation
- Inspect the databases (see commands in README)
- Modify the services and experiment
- Try stopping RabbitMQ and see how the outbox handles it
- Test idempotency by manually redelivering messages

## Troubleshooting

**Services won't start?**
```bash
docker-compose down -v
docker-compose up --build
```

**Commands not working?**
- Make sure Docker is running
- Check if ports 3000, 5432, 5433, 5672, 8080, 15672 are available
- View logs: `docker-compose logs -f`

**No shipments appearing?**
- Wait at least 5 seconds (outbox publisher interval)
- Check logs: `docker-compose logs shipping-service`
- Verify RabbitMQ: http://localhost:15672 → Queues → shipping-queue
