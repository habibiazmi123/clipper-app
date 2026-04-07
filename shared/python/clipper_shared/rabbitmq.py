import pika
import pika.exceptions
import json
import logging
import time

logger = logging.getLogger(__name__)

class RabbitMQClient:
    def __init__(self, amqp_url: str):
        self.amqp_url = amqp_url
        self.connection = None
        self.channel = None
        self._connect()

    def _connect(self):
        parameters = pika.URLParameters(self.amqp_url)
        # Add retries in production
        for i in range(5):
            try:
                self.connection = pika.BlockingConnection(parameters)
                self.channel = self.connection.channel()
                self.channel.exchange_declare(exchange="clipper.pipeline", exchange_type="topic")
                logger.info("Connected to RabbitMQ")
                return
            except pika.exceptions.AMQPConnectionError as e:
                logger.warning(f"Connection failed, retrying in 2 seconds... ({i}/5)")
                time.sleep(2)
        raise Exception("Failed to connect to RabbitMQ after retries")

    def publish(self, routing_key: str, payload: dict):
        if self.connection is None or self.connection.is_closed:
            self._connect()
        
        self.channel.basic_publish(
            exchange="clipper.pipeline",
            routing_key=routing_key,
            body=json.dumps(payload).encode('utf-8'),
            properties=pika.BasicProperties(
                delivery_mode=pika.spec.PERSISTENT_DELIVERY_MODE,
                content_type='application/json'
            )
        )

    def consume(self, queue_name: str, routing_key: str, callback):
        if self.connection is None or self.connection.is_closed:
            self._connect()

        self.channel.queue_declare(queue=queue_name, durable=True, arguments={
            'x-dead-letter-exchange': 'clipper.pipeline',
            'x-dead-letter-routing-key': f"dlq.{queue_name}"
        })
        self.channel.queue_bind(exchange="clipper.pipeline", queue=queue_name, routing_key=routing_key)

        def on_message(ch, method, properties, body):
            try:
                payload = json.loads(body.decode('utf-8'))
                success = callback(payload)
                if success:
                    ch.basic_ack(delivery_tag=method.delivery_tag)
                else:
                    logger.error(f"Message processing failed. NACKing message.")
                    ch.basic_nack(delivery_tag=method.delivery_tag, requeue=False) # send to DLQ
            except Exception as e:
                logger.error(f"Exception during message processing: {e}")
                ch.basic_nack(delivery_tag=method.delivery_tag, requeue=False) # send to DLQ

        self.channel.basic_qos(prefetch_count=1)
        self.channel.basic_consume(queue=queue_name, on_message_callback=on_message)
        
        try:
            logger.info(f"Started consuming from {queue_name}")
            self.channel.start_consuming()
        except KeyboardInterrupt:
            self.channel.stop_consuming()
        self.connection.close()
