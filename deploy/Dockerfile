FROM alpine:3.23
RUN apk add --no-cache ca-certificates && mkdir /var/cache/ecom && chown 65532:65532 /var/cache/ecom
COPY --chmod=0555 ecom /usr/local/bin/ecom
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/ecom", "mcp", "--listen", ":8000"]
