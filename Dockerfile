FROM golang:1.26.4 AS builder
WORKDIR /app
COPY main.go domain.go go.mod ./
RUN CGO_ENABLED=0 GOOS=linux go build -o lb .

FROM alpine:latest 
RUN apk --no-cache add ca-certificates
WORKDIR /root
COPY --from=builder /app/lb .
ENTRYPOINT ["/root/lb"]
