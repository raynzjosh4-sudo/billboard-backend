FROM erlang:28-alpine AS builder
WORKDIR /app
COPY src/ src/
RUN mkdir -p ebin && erlc -o ebin src/*.erl
COPY src/billboard_realtime.app.src ebin/billboard_realtime.app

FROM erlang:28-alpine
WORKDIR /app
COPY --from=builder /app/ebin /app/ebin
RUN mkdir -p /app/data
ENV PORT=8081 \
    BELL_DETS_PATH=/app/data/bells.dets
EXPOSE 8081
CMD ["erl", "-noshell", "-pa", "/app/ebin", "-eval", "application:ensure_all_started(billboard_realtime), receive stop -> ok end."]
