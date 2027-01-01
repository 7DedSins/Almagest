// Almagest: this file is ours. The frame of a book is closed: it may not run scripts, open windows, send forms or leave the page.
// WebKit has a fault (https://bugs.webkit.org/show_bug.cgi?id=218086): without `allow-scripts`, our own page hears no click in the frame.
// So Safari, and every browser on an iPhone, gets it. There the page policy and the cleaning stop the scripts of a book.
// "AppleWebKit/537.36 ... Chrome/142.0" is Chrome, which has no such fault. Safari has no word "Chrome/".
const webkit = /AppleWebKit\//.test(navigator.userAgent) && !/Chrome\//.test(navigator.userAgent)

export const sandbox = webkit ? 'allow-same-origin allow-scripts' : 'allow-same-origin'
