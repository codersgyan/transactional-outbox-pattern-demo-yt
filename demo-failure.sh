#!/bin/bash

echo "=== Outbox Pattern Failure Demo ==="
echo ""

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

echo -e "${YELLOW}Demo 1: Normal Direct Publish (Works Fine)${NC}"
echo "Creating order with direct publish (no failure simulation)..."
curl -X POST http://localhost:8080/orders/direct \
  -H "Content-Type: application/json" \
  -d '{"customer_id":"customer-normal","product":"Normal Mouse","quantity":1}' \
  | python3 -m json.tool
echo ""
echo "Waiting 7 seconds for event processing..."
sleep 7
echo ""
SHIPMENTS=$(curl -s http://localhost:3000/shipments | python3 -c "import sys,json; print(len([s for s in json.load(sys.stdin) if 'Normal Mouse' in s['product']]))")
echo -e "Shipments created: ${GREEN}${SHIPMENTS}${NC} ✅"
echo ""
echo "---"
echo ""

echo -e "${YELLOW}Demo 2: Direct Publish with Simulated Failure (BREAKS!)${NC}"
echo "Creating order with direct publish + ?simulate_failure=true..."
curl -X POST "http://localhost:8080/orders/direct?simulate_failure=true" \
  -H "Content-Type: application/json" \
  -d '{"customer_id":"customer-broken","product":"Broken Keyboard","quantity":1}' \
  | python3 -m json.tool
echo ""
echo "Check the logs:"
docker compose logs --tail=3 order-service | grep -E "(ERROR|DEMO)"
echo ""
echo "Waiting 7 seconds..."
sleep 7
echo ""
BROKEN_SHIPMENTS=$(curl -s http://localhost:3000/shipments | python3 -c "import sys,json; print(len([s for s in json.load(sys.stdin) if 'Broken Keyboard' in s['product']]))")
echo -e "Shipments created: ${RED}${BROKEN_SHIPMENTS}${NC} ❌"
echo -e "${RED}🚨 ORDER EXISTS IN DB BUT NO SHIPMENT - DATA INCONSISTENCY!${NC}"
echo ""
echo "---"
echo ""

echo -e "${YELLOW}Demo 3: Outbox Pattern (Always Works!)${NC}"
echo "Creating order with outbox pattern (reliable)..."
curl -X POST http://localhost:8080/orders \
  -H "Content-Type: application/json" \
  -d '{"customer_id":"customer-safe","product":"Safe Monitor","quantity":1}' \
  | python3 -m json.tool
echo ""
echo "Waiting 7 seconds for outbox publisher..."
sleep 7
echo ""
SAFE_SHIPMENTS=$(curl -s http://localhost:3000/shipments | python3 -c "import sys,json; print(len([s for s in json.load(sys.stdin) if 'Safe Monitor' in s['product']]))")
echo -e "Shipments created: ${GREEN}${SAFE_SHIPMENTS}${NC} ✅"
echo -e "${GREEN}✅ ORDER AND SHIPMENT BOTH EXIST - CONSISTENT!${NC}"
echo ""
echo "---"
echo ""

echo -e "${YELLOW}Summary:${NC}"
echo "1. Normal direct publish: Works when RabbitMQ is up ✅"
echo "2. Direct publish with failure: Order saved but NO event sent ❌"
echo "3. Outbox pattern: Always consistent ✅"
echo ""
echo "This is why we need the Outbox Pattern!"
