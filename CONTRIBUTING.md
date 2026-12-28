# Contributing

Almagest is in early development, so the design still moves. Please open an
issue before starting anything large.

Reports from people running book servers on slow or cloud storage are especially
welcome: which storage, how it is mounted, and what went wrong.

## Pull requests

- One change per pull request, with the smallest test that proves it.
- Go code is formatted with `gofmt`. Go tests live in `server/tests/`, web tests in
  `web/tests/`.
- After changing the `Dockerfile` or how the server starts and stops, run the container
  test. It needs Docker and removes only the containers and volumes it made:

  ```sh
  docker build -t almagest .
  cd server
  go test -tags container ./tests/container -count=1 -image almagest
  ```

- If people who run Almagest will notice the change, add a line to "Unreleased" in
  [CHANGELOG.md](CHANGELOG.md).
- New dependencies must have a permissive licence (MIT, BSD, Apache-2.0 or
  similar). Name the licence in the description.
- Database changes are new migrations, with a test from the previous version.

## Rules that do not change

- Almagest never writes to, moves or deletes a file in a library.
- A storage error never makes books look deleted.
- No DRM removal, no book downloading, no telemetry.
- Ebooks and audiobooks only. No comics and no video.

## Please do not

- Attach books. Link to a public-domain file, or describe how to build one.
- Include tokens, account names or private host names in issues, logs or
  screenshots.

## Licence

Almagest is licensed under the [MIT licence](LICENSE). By sending a pull request
you agree that your contribution is provided under the same licence. There is no
separate agreement to sign.
