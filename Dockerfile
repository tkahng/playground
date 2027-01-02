#react stage
FROM node:slim AS react-build
WORKDIR /app/ui
# Packages first, so that they are installed again only when they change.
COPY ui/package.json ui/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci
COPY ui/ ./
RUN npm run build

#build stage
FROM golang:1.27.5-alpine AS builder
WORKDIR /go/src/app
COPY . .
COPY --from=react-build /app/ui/dist ./ui/dist
# The modules and compiled packages stay in caches that all builds on the same machine share.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -o /go/bin/app -v .

#final stage
FROM alpine:latest
RUN apk --no-cache add ca-certificates
COPY --from=builder /go/bin/app /app
ENTRYPOINT ["/app", "serve"]
LABEL Name=playground Version=0.0.1
EXPOSE 8080
