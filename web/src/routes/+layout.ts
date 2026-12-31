// Every page asks the server for its content in the browser, so there is nothing to draw while building.
export const ssr = false;
// An address such as /book/abc is not known while building. The Go program sends 200.html for it.
export const prerender = false;
