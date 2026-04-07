FROM python:3.11-slim

WORKDIR /app

# Install system dependencies (ffmpeg)
RUN apt-get update && apt-get install -y ffmpeg && rm -rf /var/lib/apt/lists/*

# Install shared library
COPY shared/python /shared/python
RUN pip install -e /shared/python

# Install service dependencies
COPY services/transcription/requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt

# Copy application code
COPY services/transcription/ .

# Since we use CPU faster-whisper, we specify the environment
ENV WHISPER_DEVICE=cpu
ENV OMP_NUM_THREADS=4

EXPOSE 8000
CMD ["python", "main.py"]
