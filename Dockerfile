FROM node:26.15.1-alpine3.25 AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web ./
RUN npm run build

FROM golang:1.26.12-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
# Yalnızca Go kaynakları: arayüz değişince Go yeniden derlenmez
COPY cmd ./cmd
COPY internal ./internal
# Go testleri sayfanın örnek cevaplarını gerçek cevaplarla karşılaştırır
COPY web/src/testdata ./web/src/testdata
RUN CGO_ENABLED=0 go build -o /out/ ./cmd/...

FROM alpine:3.25.1
COPY --from=build /out/ /usr/local/bin/
COPY --from=web /web/dist /srv/web
USER nobody
EXPOSE 8080
