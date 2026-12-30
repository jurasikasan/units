# gate-keys, our checker for API keys: a static binary beside Authelia.
FROM golang:1.27.3 AS keys
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build -o /out/gate-keys ./cmd/gate-keys

FROM authelia/authelia:4.39.28

COPY configuration.yml /config/configuration.yml
COPY entrypoint.sh /gate-entrypoint.sh
COPY gate-user /usr/local/bin/gate-user
COPY --from=keys /out/gate-keys /usr/local/bin/gate-keys

ENV X_AUTHELIA_CONFIG_FILTERS=template \
    AUTHELIA_SESSION_SECRET_FILE=/secrets/session \
    AUTHELIA_STORAGE_ENCRYPTION_KEY_FILE=/secrets/storage \
    AUTHELIA_IDENTITY_VALIDATION_RESET_PASSWORD_JWT_SECRET_FILE=/secrets/reset-jwt \
    AUTHELIA_IDENTITY_PROVIDERS_OIDC_HMAC_SECRET_FILE=/secrets/oidc-hmac

# 9091 Authelia (the login page, its API); 9092 gate-keys, where nginx's
# auth_request asks: our API keys, and everything else passed on to 9091; and
# the admin's door, /gate/api/.
EXPOSE 9091 9092
ENTRYPOINT ["/gate-entrypoint.sh"]
