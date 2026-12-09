FROM node:22-alpine
WORKDIR /app
RUN npm init -y >/dev/null && npm install --no-audit --no-fund pg@8 postgres@3 ioredis@5 redis@5 mysql2@3 >/dev/null
COPY index.mjs .
CMD ["node", "index.mjs"]
