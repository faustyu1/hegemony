FROM mirror.gcr.io/oven/bun:1-alpine AS web
WORKDIR /src/web
COPY web/package.json web/bun.lock ./
RUN bun install --frozen-lockfile
COPY web/ ./
RUN bun run build

FROM mirror.gcr.io/library/golang:1.26-alpine AS go
ENV GOTOOLCHAIN=auto
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY migrations/ ./migrations/
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -o /server ./cmd/server

FROM mirror.gcr.io/library/postgres:17-alpine
WORKDIR /
COPY --from=go /server /server
COPY --from=web /src/web/dist /web/dist
USER 65532:65532
ENTRYPOINT ["/server", "-container"]
