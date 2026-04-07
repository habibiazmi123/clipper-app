import os
import threading
import uvicorn
from app.api import app
from app.queue_worker import TranscriptionWorker
import logging

logging.basicConfig(level=logging.INFO)
logger = logging.getLogger(__name__)

def start_api():
    logger.info("Starting FastAPI server...")
    uvicorn.run(app, host="0.0.0.0", port=8000)

def start_worker():
    logger.info("Starting transcription queue worker...")
    worker = TranscriptionWorker()
    worker.start()

if __name__ == "__main__":
    # Start the RabbitMQ worker in a background thread
    worker_thread = threading.Thread(target=start_worker, daemon=True)
    worker_thread.start()

    # Start FastAPI in the main thread (blocks here)
    start_api()
