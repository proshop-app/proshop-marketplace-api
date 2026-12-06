# Сборка в образе Go той же версии, что в директиве toolchain в go.mod, запуск —
# статический бинарник на scratch от непривилегированного пользователя.
# Базовый образ закреплён тегом и дайджестом; реестр — BASE_REGISTRY.
ARG BASE_REGISTRY=docker.io

FROM ${BASE_REGISTRY}/library/golang:1.26.11-alpine@sha256:ecb67f987aa1a57794c91d19ade7ae0209f2f0f5496aaef9e6ae85ddf92d02ab AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOOS=linux GOTOOLCHAIN=local

COPY go.mod go.sum ./
RUN go mod download

COPY deploy/licenses /licenses
COPY internal/infrastructure/geocity/data/README.md /licenses/hflabs-city.txt
COPY deploy/reference /reference
RUN find /reference -type d -exec chmod 0555 {} \; \
 && find /reference -type f -exec chmod 0444 {} \;

COPY cmd ./cmd
# make taxonomy-artifact помещает проверенный JSON в контекст сборки.
COPY internal ./internal
COPY pkg ./pkg
RUN go build -trimpath -ldflags="-s -w" -o /out/marketplace ./cmd/marketplace \
 && go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate \
 && go build -trimpath -ldflags="-s -w" -o /out/taxonomy ./cmd/taxonomy \
 && /out/taxonomy check >/dev/null \
 && go build -trimpath -ldflags="-s -w" -o /out/geoip-update ./cmd/geoip

FROM scratch AS taxonomy
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/taxonomy /taxonomy
USER 65532:65532
ENTRYPOINT ["/taxonomy"]
CMD ["check"]

FROM scratch AS runtime
COPY --from=build /licenses /licenses
COPY --from=build --chown=65532:65532 /reference /reference
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/marketplace /out/migrate /out/taxonomy /out/geoip-update /
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/marketplace"]
