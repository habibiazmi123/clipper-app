FROM python:3.11-slim

WORKDIR /app

COPY shared/python /shared/python
RUN pip install -e /shared/python

COPY services/caption-renderer/requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt

COPY services/caption-renderer/ .

EXPOSE 8000
CMD ["python", "main.py"]
