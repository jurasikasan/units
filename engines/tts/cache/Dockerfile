FROM nginx:1.31-alpine

# nginx's own; the image ships the njs module, loaded here.
RUN sed -i '1i load_module modules/ngx_http_js_module.so;' /etc/nginx/nginx.conf \
 && rm /etc/nginx/conf.d/default.conf \
 && mkdir -p /data && chown nginx:nginx /data

COPY key.js /etc/nginx/njs/key.js
COPY templates/ /etc/nginx/templates/
COPY warm.sh /docker-entrypoint.d/90-warm.sh
COPY resolver.envsh /docker-entrypoint.d/16-cache-resolver.envsh

# Defaults; envsubst leaves an unset ${X} empty, which nginx would refuse.
ENV CACHE_MAX_BYTES=1g \
    CACHE_INACTIVE=365d \
    CACHE_UPSTREAM_TIMEOUT=60s \
    CACHE_UPSTREAM_REVISION="" \
    CACHE_WARM_FILE="" \
    CACHE_RESOLVER="" \
    CACHE_RESOLVER_VALID=10s \
    NGINX_ENTRYPOINT_LOCAL_RESOLVERS=1 \
    PORT=8080 \
    NGINX_ENVSUBST_FILTER="CACHE_|PORT"

EXPOSE 8080/tcp
VOLUME /data
