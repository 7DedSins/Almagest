# foliate-js

The EPUB engine of the reader: [foliate-js](https://github.com/johnfactotum/foliate-js) by John Factotum, MIT licence, at the commit
`78914aef4466eb960965702401634c2cb348e9b1`. The licence is in `web/static/licences/foliate-js.txt`.

It has no releases, and the package with this name on npm is from somebody else. So the files that we need are kept here as a copy.
They keep the style of the original, so that a comparison with a newer version stays easy.

Left out: all other formats, search, reading aloud and sound. Every repair has a comment that begins with `Almagest:`.

| File | Repair |
|---|---|
| `paginator.js` | After the last page it says `end` instead of going to chapter `null`. An error no longer locks the page for ever, and reaches our page. Nothing runs after a book was closed |
| `fixed-layout.js` | Says `end` after the last page |
| `sandbox.js` | Our own file. Only WebKit gets `allow-scripts` for the frame of a book. The original gives it to every browser |
| `view.js` | Errors reach our page. A link to another website is never opened |
| `epub.js` | Calls our cleaning for every chapter. Finds pictures that the book forgot to list. Keeps links right when a chapter is missing. Accepts `&nbsp;` in the lists of the book, and a wrong `%` in an address |
