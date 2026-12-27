FROM node:22-bookworm AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
COPY contracts/ /src/contracts/
RUN npm run build

FROM golang:1.27-bookworm AS server
WORKDIR /src/server/
ENV CGO_ENABLED=0
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=web /src/web/build/ ./internal/webdist/dist/
RUN go build -trimpath -o /out/almagest ./cmd/almagest
# The last stage has no shell, so the empty data folder is made here.
RUN mkdir /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=server /out/almagest /almagest
# An empty volume mounted at /data takes the owner and mode of this folder. 65532
# is the "nonroot" user of this base image. Mode 1777 lets any other --user start
# too. The program then creates /data/db for its own user only.
COPY --from=server --chown=65532:65532 --chmod=1777 /out/data /data
WORKDIR /tmp 
EXPOSE 8080
USER nonroot
ENTRYPOINT ["/almagest"]
CMD ["serve"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 CMD ["/almagest", "healthcheck"]