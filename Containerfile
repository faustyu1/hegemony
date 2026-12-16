FROM docker.io/library/postgres:19-alpine
WORKDIR /
COPY .build/server /server
COPY web/dist /web/dist
USER 65532:65532
ENTRYPOINT ["/server", "-container"]
