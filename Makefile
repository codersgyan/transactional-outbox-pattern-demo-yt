.PHONY: up down logs clean test-order test-shipments help

help:
	@echo "Available commands:"
	@echo "  make up              - Start all services"
	@echo "  make down            - Stop all services"
	@echo "  make logs            - View all logs"
	@echo "  make clean           - Stop services and remove volumes"
	@echo "  make test-order      - Create a test order"
	@echo "  make test-shipments  - List all shipments"
	@echo "  make test-orders     - List all orders"

up:
	docker-compose up --build -d

down:
	docker-compose down

logs:
	docker-compose logs -f

clean:
	docker-compose down -v
	rm -rf order-service/order-service

test-order:
	@echo "Creating test order..."
	@curl -X POST http://localhost:8080/orders \
		-H "Content-Type: application/json" \
		-d '{"customer_id":"customer-$(shell date +%s)","product":"Laptop","quantity":2}' \
		| jq .

test-orders:
	@echo "Fetching all orders..."
	@curl -s http://localhost:8080/orders/list | jq .

test-shipments:
	@echo "Fetching all shipments..."
	@curl -s http://localhost:3000/shipments | jq .

test-health:
	@echo "Order Service Health:"
	@curl -s http://localhost:8080/health | jq .
	@echo "\nShipping Service Health:"
	@curl -s http://localhost:3000/health | jq .
