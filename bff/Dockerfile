FROM golang:1.26.2-alpine AS development
WORKDIR /app
COPY go.mod ./
COPY . .
RUN go build -o /tmp/bff ./cmd/bff
CMD ["/tmp/bff"]
