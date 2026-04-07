import os
import threading
import uvicorn
from app.api import app
from app.queue_worker import HookDetectionWorker
import logging

logging.basicConfig(level=logging.INFO)
logger = logging.getLogger(__name__)

def start_api():
    logger.info("Starting FastAPI server...")
    uvicorn.run(app, host="0.0.0.0", port=8000)

def start_worker():
    logger.info("Starting hook detection queue worker...")
    worker = HookDetectionWorker()
    worker.start()

if __name__ == "__main__":
    worker_thread = threading.Thread(target=start_worker, daemon=True)
    worker_thread.start()

    start_api()
