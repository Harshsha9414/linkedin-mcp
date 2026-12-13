# Multi-stage build: compile in Go toolchain image, ship a tiny runtime image.
FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /bin/linkedin-mcp ./cmd/server

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata \
    && adduser -D -u 10001 mcp
COPY --from=build /bin/linkedin-mcp /usr/local/bin/linkedin-mcp

# Inside a container the server must listen on 0.0.0.0 for port mapping to work.
ENV ADDR=0.0.0.0:8080
USER mcp
EXPOSE 8080
ENTRYPOINT ["linkedin-mcp"]
