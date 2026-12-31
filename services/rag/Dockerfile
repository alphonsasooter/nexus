FROM python:3.12-slim

WORKDIR /app

COPY requirements.txt .
# Install the CPU-only torch build first (from PyTorch's own index) — the
# default PyPI torch wheel bundles full NVIDIA CUDA libraries (several GB)
# that are useless without a GPU and massively slow down this build.
RUN pip install --no-cache-dir torch==2.4.1 --index-url https://download.pytorch.org/whl/cpu
RUN pip install --no-cache-dir -r requirements.txt

COPY . .

EXPOSE 8080
CMD ["uvicorn", "main:app", "--host", "0.0.0.0", "--port", "8080"]
