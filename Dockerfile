# BUILDPLATFORM is the computer that builds, for example linux/amd64. TARGETARCH is what the
# image is for, for example arm64. Both stages run on the building computer, without emulation.
# The text after @ is the fingerprint of one exact image, so a build never uses another one unseen. Dependabot updates it.
FROM --platform=$BUILDPLATFORM node:26-bookworm@sha256:46b1474ea201f33d5e7e48161021d9951de265d886ec0e638ebfb430ac3e84be AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
COPY contracts/ /src/contracts/
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS server
WORKDIR /src/server/
ENV CGO_ENABLED=0
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=web /src/web/build/ ./internal/webdist/dist/
# These lines come after the downloads, so amd64 and arm64 share everything above.
ARG TARGETOS TARGETARCH
ARG VERSION=dev
ARG COMMIT=unknown
# The licences of all Go packages inside the program. "npm run build" has already made web.txt for the web page.
RUN NOTICES_GOOS=$TARGETOS NOTICES_GOARCH=$TARGETARCH go run ./cmd/notices -out internal/webdist/dist/licences/server.txt
# Go compiles for another system by itself. -X puts the details that "almagest version" prints in the program.
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags "-X github.com/7DedSins/Almagest/server/internal/version.Version=$VERSION -X github.com/7DedSins/Almagest/server/internal/version.Commit=$COMMIT" \
    -o /out/almagest ./cmd/almagest
# The last stage has no shell, so the empty data folder is made here. An empty volume mounted at /data takes the owner and mode
# of this folder. 65532 is the "nonroot" user of the last image. Mode 1777 lets any other --user start too. The program then
# creates /data/db for its own user only. "COPY --chmod" would not do: plain "docker build" ignores it for the folder itself.
RUN mkdir /out/data && chown 65532:65532 /out/data && chmod 1777 /out/data

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
# An ARG ends with its stage, so the last stage names them again.
ARG VERSION=dev
ARG COMMIT=unknown
# Docker tools and GitHub read these standard names.
LABEL org.opencontainers.image.title="Almagest" \
      org.opencontainers.image.description="A self-hosted server for ebooks and audiobooks" \
      org.opencontainers.image.source="https://github.com/7DedSins/Almagest" \
      org.opencontainers.image.licenses="MIT" \
      org.opencontainers.image.version="$VERSION" \
      org.opencontainers.image.revision="$COMMIT"
# /almagest and the empty folder /data
COPY --from=server /out/ /
WORKDIR /tmp 
EXPOSE 8080
USER nonroot
ENTRYPOINT ["/almagest"]
CMD ["serve"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 CMD ["/almagest", "healthcheck"]