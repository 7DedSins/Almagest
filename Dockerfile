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

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=server /out/almagest /almagest
WORKDIR /tmp 
EXPOSE 8080
USER nonroot
ENTRYPOINT ["/almagest"]
CMD ["serve"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 CMD ["/almagest", "healthcheck"]