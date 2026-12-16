# syntax=docker/dockerfile:1

# Checks, tests and deploys the relay (a Cloudflare Worker) in a container,
# the same way locally and in CI:
#   test    Type checks and runs the tests on the local Workers runtime.
#   deploy  Runs `wrangler deploy`; needs CLOUDFLARE_API_TOKEN in the
#           environment at run time (the account is in wrangler.jsonc).

ARG NODE_VERSION=24

FROM node:${NODE_VERSION}-bookworm-slim@sha256:115c0283a4266dd3efe6c0cd3841738842d8fd66fb8b4fd2eebbaee2ff7d27b8 AS deps
# workerd (the local Workers runtime) refuses to start without CA certificates.
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /relay
COPY package.json package-lock.json .npmrc ./
RUN npm ci
COPY . .
ENV WRANGLER_SEND_METRICS=false

FROM deps AS test
RUN npm run check && npm test

FROM deps AS deploy
CMD ["npx", "wrangler", "deploy"]
