# syntax=docker/dockerfile:1

# 1) Build the web app.
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# 2) Build a static Go binary with the web app embedded.
FROM golang:1.24-alpine AS server
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
ARG VERSION=dev
ARG COMMIT=none
RUN CGO_ENABLED=0 go build -trimpath \
      -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
      -o /out/hybrid-pm ./cmd/server

# 3) Minimal runtime: one binary, non-root, no shell.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=server /out/hybrid-pm /hybrid-pm
ENV APP_ENV=prod HTTP_ADDR=:8080
EXPOSE 8080
USER nonroot
ENTRYPOINT ["/hybrid-pm"]
