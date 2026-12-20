FROM python:3.13-slim
COPY --from=ghcr.io/astral-sh/uv:latest /uv /usr/local/bin/uv
WORKDIR /app
COPY pyproject.toml uv.lock ./
RUN uv sync --frozen --no-dev
COPY server.py ./
ENV MCP_HOST=0.0.0.0 MCP_PORT=8766 DATA_DIR=/data BRIDGE_URL=http://bridge:8765
CMD ["uv", "run", "--no-dev", "python", "server.py", "--http"]
