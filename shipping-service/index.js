const express = require('express');
const amqp = require('amqplib');
const { Pool } = require('pg');

const app = express();
app.use(express.json());

// PostgreSQL connection
const pool = new Pool({
    host: process.env.DB_HOST || 'localhost',
    port: process.env.DB_PORT || 5433,
    database: process.env.DB_NAME || 'shippingdb',
    user: process.env.DB_USER || 'postgres',
    password: process.env.DB_PASSWORD || 'postgres',
});

let rabbitChannel;

// Initialize database schema
async function initSchema() {
    const client = await pool.connect();
    try {
        await client.query(`
      CREATE TABLE IF NOT EXISTS shipments (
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

      CREATE TABLE IF NOT EXISTS processed_events (
        event_id VARCHAR(36) PRIMARY KEY,
        processed_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
      );

      CREATE INDEX IF NOT EXISTS idx_shipments_order_id ON shipments(order_id);
      CREATE INDEX IF NOT EXISTS idx_processed_events ON processed_events(processed_at);
    `);
        console.log('Database schema initialized');
    } finally {
        client.release();
    }
}

// Connect to RabbitMQ and start consuming
async function connectRabbitMQ() {
    const rabbitURL = process.env.RABBITMQ_URL || 'amqp://guest:guest@localhost:5672';

    let retries = 30;
    while (retries > 0) {
        try {
            console.log(`Connecting to RabbitMQ... (attempt ${31 - retries}/30)`);
            const connection = await amqp.connect(rabbitURL);
            rabbitChannel = await connection.createChannel();

            // Declare exchange
            await rabbitChannel.assertExchange('orders', 'topic', { durable: true });

            // Declare queue
            const q = await rabbitChannel.assertQueue('shipping-queue', { durable: true });

            // Bind queue to exchange
            await rabbitChannel.bindQueue(q.queue, 'orders', 'order.created');

            console.log('Connected to RabbitMQ, waiting for messages...');

            // Consume messages
            rabbitChannel.consume(q.queue, async (msg) => {
                if (msg !== null) {
                    try {
                        const content = JSON.parse(msg.content.toString());
                        console.log('Received event:', content);

                        await processOrderEvent(content);

                        // Acknowledge message
                        rabbitChannel.ack(msg);
                    } catch (error) {
                        console.error('Error processing message:', error);
                        // Reject and requeue the message
                        rabbitChannel.nack(msg, false, true);
                    }
                }
            });

            return;
        } catch (error) {
            console.error('Failed to connect to RabbitMQ:', error.message);
            retries--;
            if (retries === 0) {
                throw new Error('Failed to connect to RabbitMQ after 30 attempts');
            }
            await new Promise((resolve) => setTimeout(resolve, 2000));
        }
    }
}

// Process order event (idempotent)
async function processOrderEvent(event) {
    const client = await pool.connect();

    try {
        await client.query('BEGIN');

        // Check if event already processed (idempotency)
        const existingEvent = await client.query(
            'SELECT event_id FROM processed_events WHERE event_id = $1',
            [event.event_id]
        );

        if (existingEvent.rows.length > 0) {
            console.log(`Event ${event.event_id} already processed, skipping...`);
            await client.query('COMMIT');
            return;
        }

        // Parse payload
        const payload =
            typeof event.payload === 'string' ? JSON.parse(event.payload) : event.payload;

        // Create shipment
        const trackingNumber = `SHIP-${Date.now()}-${Math.random()
            .toString(36)
            .substr(2, 9)
            .toUpperCase()}`;

        await client.query(
            `INSERT INTO shipments (order_id, customer_id, product, quantity, status, tracking_number)
       VALUES ($1, $2, $3, $4, $5, $6)`,
            [
                payload.order_id,
                payload.customer_id,
                payload.product,
                payload.quantity,
                'PROCESSING',
                trackingNumber,
            ]
        );

        // Mark event as processed
        await client.query('INSERT INTO processed_events (event_id) VALUES ($1)', [event.event_id]);

        await client.query('COMMIT');

        console.log(`Shipment created for order ${payload.order_id}, tracking: ${trackingNumber}`);
    } catch (error) {
        await client.query('ROLLBACK');
        console.error('Error processing order event:', error);
        throw error;
    } finally {
        client.release();
    }
}

// REST API endpoints
app.get('/health', (req, res) => {
    res.json({ status: 'healthy' });
});

// Start server
async function start() {
    try {
        // Wait for database
        let dbConnected = false;
        for (let i = 0; i < 30; i++) {
            try {
                await pool.query('SELECT 1');
                dbConnected = true;
                console.log('Connected to database');
                break;
            } catch (error) {
                console.log(`Waiting for database... (attempt ${i + 1}/30)`);
                await new Promise((resolve) => setTimeout(resolve, 2000));
            }
        }

        if (!dbConnected) {
            throw new Error('Failed to connect to database');
        }

        // Initialize schema
        await initSchema();

        // Connect to RabbitMQ
        await connectRabbitMQ();

        // Start HTTP server
        const PORT = process.env.PORT || 3000;
        app.listen(PORT, () => {
            console.log(`Shipping Service listening on port ${PORT}`);
        });
    } catch (error) {
        console.error('Failed to start service:', error);
        process.exit(1);
    }
}

start();
