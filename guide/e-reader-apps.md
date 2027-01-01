# Downloads and e-reader apps

## Download a book

The page of a book has a Download button for each of its files. The first time, Almagest copies the file into `/data/blobs`
and then sends the copy. Later downloads do not touch your storage, so they also work while a drive is off. A download that
stopped can be continued.

The copies take at most 4 GiB, and Almagest keeps 2 GiB free on the disk of `/data`. When there is no more room, the copy that
was used longest ago is deleted first. You can change both in the [settings file](settings.md):

```yaml
cache:
  max_size: 20GiB
  min_free: 5GiB
```

You may delete `/data/blobs` while Almagest is stopped. Books are copied again when somebody asks for them.

## Use an e-reader app

Apps that read OPDS, such as KOReader, can show your library and download books.

1. In Almagest, open Settings, Your devices, and make an app password. It is shown once.
2. In the app, add a catalog with the address `http://<this computer>:5200/opds/v1.2/catalog` (or your HTTPS address), your
   user name and the app password.

An app password opens the catalog and nothing else. Each account makes its own, and each can be ended by itself. **Over plain
HTTP it is sent with every request without protection**, so use HTTPS or a VPN.

The catalog has no search, because the standard puts the searched words in the address, where logs can keep them. Browse by
title, author, series or library instead.

The place in a book is not shared with the app yet. That is planned for 0.7.

This was not yet tried with a real e-reader app.
