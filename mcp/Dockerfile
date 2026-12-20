FROM python:3.13-slim
RUN pip install --no-cache-dir "uv>=0.11,<0.12"
WORKDIR /app
COPY pyproject.toml uv.lock ./
RUN uv sync --frozen --no-dev
COPY server.py ./
ENV MCP_HOST=0.0.0.0 MCP_PORT=8766 DATA_DIR=/data BRIDGE_URL=http://bridge:8765
ENV PATH="/app/.venv/bin:$PATH" PYTHONDONTWRITEBYTECODE=1
CMD ["python", "server.py", "--http"]
