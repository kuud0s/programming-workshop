FROM golang:1.26-alpine AS builder
WORKDIR /app

COPY . .

RUN go mod tidy

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /speed-test .

FROM scratch
COPY --from=builder /speed-test /speed-test
ENTRYPOINT ["/speed-test"]