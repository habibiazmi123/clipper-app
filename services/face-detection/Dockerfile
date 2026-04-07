FROM python:3.11-slim

WORKDIR /app

RUN apt-get update && apt-get install -y ffmpeg libsm6 libxext6 libgl1 && rm -rf /var/lib/apt/lists/*

COPY shared/python /shared/python
RUN pip install -e /shared/python

COPY services/face-detection/requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt

COPY services/face-detection/ .

EXPOSE 8000
CMD ["python", "main.py"]
