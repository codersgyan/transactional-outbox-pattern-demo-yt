#!/bin/bash

echo "=== Outbox Pattern Test Script ==="
echo ""

# Colors for output
GREEN='\033[0;32m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Function to print section headers
print_header() {
    echo -e "${BLUE}=== $1 ===${NC}"
}

# Function to wait for user
wait_for_user() {
    echo ""
    read -p "Press Enter to continue..."
    echo ""
}

print_header "1. Health Check"
echo "Order Service:"
curl -s http://localhost:8080/health | jq .
echo ""
echo "Shipping Service:"
curl -s http://localhost:3000/health | jq .
wait_for_user

print_header "2. Creating Order #1 (Laptop)"
ORDER1=$(curl -s -X POST http://localhost:8080/orders \
    -H "Content-Type: application/json" \
    -d '{
        "customer_id": "customer-001",
        "product": "Laptop",
        "quantity": 2
    }')
echo "$ORDER1" | jq .
ORDER1_ID=$(echo "$ORDER1" | jq -r .id)
echo -e "${GREEN}Order ID: $ORDER1_ID${NC}"
wait_for_user

print_header "3. Creating Order #2 (Mouse)"
ORDER2=$(curl -s -X POST http://localhost:8080/orders \
    -H "Content-Type: application/json" \
    -d '{
        "customer_id": "customer-002",
        "product": "Wireless Mouse",
        "quantity": 5
    }')
echo "$ORDER2" | jq .
ORDER2_ID=$(echo "$ORDER2" | jq -r .id)
echo -e "${GREEN}Order ID: $ORDER2_ID${NC}"
wait_for_user

print_header "4. Creating Order #3 (Keyboard)"
ORDER3=$(curl -s -X POST http://localhost:8080/orders \
    -H "Content-Type: application/json" \
    -d '{
        "customer_id": "customer-001",
        "product": "Mechanical Keyboard",
        "quantity": 1
    }')
echo "$ORDER3" | jq .
ORDER3_ID=$(echo "$ORDER3" | jq -r .id)
echo -e "${GREEN}Order ID: $ORDER3_ID${NC}"
wait_for_user

print_header "5. List All Orders"
curl -s http://localhost:8080/orders/list | jq .
wait_for_user

print_header "6. Waiting for events to be published (10 seconds)..."
echo "The outbox publisher runs every 5 seconds..."
for i in {10..1}; do
    echo -n "$i "
    sleep 1
done
echo ""
wait_for_user

print_header "7. List All Shipments"
curl -s http://localhost:3000/shipments | jq .
wait_for_user

print_header "8. Get Shipment for Order #1"
curl -s http://localhost:3000/shipments/order/$ORDER1_ID | jq .
wait_for_user

print_header "Test Complete!"
echo "You can:"
echo "  - Create more orders: curl -X POST http://localhost:8080/orders -H 'Content-Type: application/json' -d '{\"customer_id\":\"...\",\"product\":\"...\",\"quantity\":1}'"
echo "  - View RabbitMQ Management UI: http://localhost:15672 (guest/guest)"
echo "  - Check logs: docker-compose logs -f"
echo "  - Access databases: docker exec -it order-db psql -U postgres -d orderdb"
echo ""
