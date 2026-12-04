FROM golang:1.26.2-alpine AS development
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -o /tmp/core-api ./cmd/core-api
CMD ["/tmp/core-api"]
