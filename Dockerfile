# The app and the model behind its question box, in one image.
FROM node:24-slim AS web
WORKDIR /src
COPY web/package*.json ./
RUN npm ci
COPY web .
RUN npm run build

FROM golang:1.27 AS server
WORKDIR /src
COPY server .
RUN mkdir -p vectors && CGO_ENABLED=0 go build -o /medcheck .

FROM ollama/ollama:0.40.26 AS model
ENV OLLAMA_MODELS=/models
RUN ollama serve & until ollama list >/dev/null 2>&1; do sleep 1; done; ollama pull embeddinggemma
# No graphics card here, so leave those libraries out.
RUN rm -rf /usr/lib/ollama/cuda* /usr/lib/ollama/mlx* /usr/lib/ollama/vulkan*

FROM debian:stable-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates && rm -rf /var/lib/apt/lists/* && useradd -m -u 1000 app
COPY --from=model /usr/bin/ollama /usr/bin/ollama
COPY --from=model /usr/lib/ollama /usr/lib/ollama
COPY --from=model --chown=app /models /models
COPY --from=web --chown=app /src/dist /app/web/dist
COPY --from=server /medcheck /usr/bin/medcheck
# Made with "medcheck vectors 150". Without them, first questions are slow.
COPY --from=server --chown=app /src/vectors /app/server/vectors
RUN chown app /app/server
USER app
WORKDIR /app/server
ENV PORT=8080 OLLAMA_MODELS=/models OLLAMA_KEEP_ALIVE=-1
EXPOSE 8080
CMD ["sh", "-c", "ollama serve >/dev/null 2>&1 & exec medcheck serve"]
