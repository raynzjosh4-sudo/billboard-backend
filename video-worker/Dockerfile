FROM golang:1.24-alpine AS builder
WORKDIR /src
COPY main.go ./
RUN go mod init billboard-video-worker && go build -o /video-worker .

FROM alpine:3.21
RUN apk add --no-cache ffmpeg ca-certificates curl
COPY --from=builder /video-worker /usr/local/bin/video-worker
ENV PORT=8080
EXPOSE 8080
CMD ["/usr/local/bin/video-worker"]
