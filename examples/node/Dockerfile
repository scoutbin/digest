FROM node:26.13.1-trixie-slim@sha256:abe7e5a82b61a8ef67b315b85497c9e65173387ccf2f4a029248184b8e020be5

WORKDIR /app
RUN npm install --global corepack@0.36.0 && corepack enable pnpm
COPY package.json pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile --prod
COPY stacks ./
COPY src ./src

USER node
ENTRYPOINT ["/bin/sh", "-c", "exec node src/main.js \"$0\" 2>&1"]
