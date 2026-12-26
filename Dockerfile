FROM docker.io/library/node:22-alpine AS frontend
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM docker.io/library/golang:1.24-alpine AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY --from=frontend /src/web/dist ./cmd/taskboard/web/dist
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /taskboard ./cmd/taskboard

FROM docker.io/library/alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
COPY --from=backend /taskboard /usr/local/bin/taskboard
ENV TASKBOARD_DB=/data/taskboard.db
WORKDIR /data
VOLUME ["/data"]
EXPOSE 3010
ENTRYPOINT ["taskboard"]
CMD ["start", "--foreground"]
