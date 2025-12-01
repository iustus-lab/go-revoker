FROM golang:1.25-alpine3.22 AS builder

ARG VERSION=dev

WORKDIR /build

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s -X main.version=${VERSION}" -o revoker .

FROM alpine:3.22

RUN apk --no-cache add ca-certificates

RUN addgroup -g 1001 -S revoker && \
    adduser -u 1001 -S revoker -G revoker

WORKDIR /app

COPY --from=builder /build/revoker .

RUN chown -R revoker:revoker /app

USER revoker

EXPOSE 8080

CMD ["./revoker"]
