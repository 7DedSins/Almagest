# Almagest web app

A SvelteKit static site. The built files are embedded in the Go server.

```sh
npm ci
npm run dev      # development server
npm run check    # type checks
npm test         # unit tests in tests/
npm run build    # writes web/build
```

The browser tests in `tests/browser` use the real program, so they need two programs from the folder
`server`, built after `web/build` was copied to `server/internal/webdist/dist`. GitHub runs them in Chromium,
Firefox and WebKit.

```sh
go build -o /tmp/programs/ ./cmd/almagest ./tests/madeup      # in server/
npx playwright install --only-shell chromium                   # in web/, once
TEST_PROGRAM=/tmp/programs/almagest TEST_MADEUP=/tmp/programs/madeup npm run test:browser -- --project=chromium
```
