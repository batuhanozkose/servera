FROM oven/bun:1-alpine
WORKDIR /app
RUN bun init -y >/dev/null 2>&1; bun add postgres@3 ioredis@5 >/dev/null
COPY index.ts .
CMD ["bun", "index.ts"]
