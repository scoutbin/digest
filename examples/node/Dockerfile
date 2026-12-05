FROM node:26.14.0-trixie-slim@sha256:0266f6c9d930c7e62881a56f737231ea23fc02b0e96703da0784a09032f71389

WORKDIR /app
RUN npm install --global corepack@0.36.0 && corepack enable pnpm
COPY package.json pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile --prod
COPY stacks ./
COPY src ./src

USER node
ENTRYPOINT ["/bin/sh", "-c", "exec node src/main.js \"$0\" 2>&1"]
