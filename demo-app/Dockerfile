FROM python:3.13-slim@sha256:8ecf205d1da0963036b80808e1d91b2a92c6eb305ecf9e663b5b4934e33d0f1f

WORKDIR /app
COPY requirements.txt .
# pip is not needed at run time, and its bundled libraries had known vulnerabilities.
RUN pip install --no-cache-dir -r requirements.txt && pip uninstall -y pip
COPY app.py .

# A bad release is this same image built with a fault switched on.
ARG APP_VERSION=dev
ARG FAULT_ERROR_RATE=
ARG FAULT_LATENCY_MS=
ARG FAULT_LEAK_MB_PER_SECOND=
ARG FAULT_OVERLOAD_RPS=
ARG FAULT_CRASH_ON_START=
ENV APP_VERSION=$APP_VERSION \
    FAULT_ERROR_RATE=$FAULT_ERROR_RATE \
    FAULT_LATENCY_MS=$FAULT_LATENCY_MS \
    FAULT_LEAK_MB_PER_SECOND=$FAULT_LEAK_MB_PER_SECOND \
    FAULT_OVERLOAD_RPS=$FAULT_OVERLOAD_RPS \
    FAULT_CRASH_ON_START=$FAULT_CRASH_ON_START \
    PYTHONDONTWRITEBYTECODE=1

USER 10001:10001
EXPOSE 8000
CMD ["uvicorn", "app:app", "--host", "0.0.0.0", "--port", "8000", "--no-access-log"]
