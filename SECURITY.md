# Security

## Reporting

Please do not open a public issue for a vulnerability. Use GitHub's private
vulnerability reporting on this repository (Security → Report a
vulnerability). Include the version or commit, what an attacker needs, and
what they gain.

Only the newest version gets repairs. A repair of 0.1 is 0.1.1, and the image `0.1` then gets it too.

Each image has a proof that GitHub built it from this repository. [The guide](guide/install.md#which-version) says how to check it.

## What counts

Almagest parses files it did not create and serves them to browsers, so these
are in scope and taken seriously:

- A crafted EPUB or PDF that crashes the server or the worker, exhausts
  memory or disk, reads or writes outside its cache, or reaches the network.
- Book content that escapes the reader sandbox, reads another book, or
  obtains the session.
- Any way to read a book, a position or an annotation without the right
  account, or with a revoked token.
- Any way to make Almagest write to, move or delete a source file.
- A credential appearing in a URL, a log line or an error message.

## What Almagest does not defend against

- Someone with shell access to the host or to the cloud account.
- An rclone remote that is itself compromised.
- Running with the hardening removed (as root, with a writable library mount,
  with the worker given a network).
