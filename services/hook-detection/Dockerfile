FROM python:3.11-slim

WORKDIR /app

# Install shared library
COPY shared/python /shared/python
RUN pip install -e /shared/python

# Install service dependencies
COPY services/hook-detection/requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt

# Copy application code
COPY services/hook-detection/ .

EXPOSE 8000
CMD ["python", "main.py"]
