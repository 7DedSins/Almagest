// SHA-1 here only undoes the scrambling of EPUB fonts. It is never used for security.
export async function sha1(text: string): Promise<Uint8Array> {
	const input = new TextEncoder().encode(text);
	const data = new Uint8Array(Math.ceil((input.length + 9) / 64) * 64);
	data.set(input);
	data[input.length] = 0x80;
	const view = new DataView(data.buffer);
	view.setBigUint64(data.length - 8, BigInt(input.length) * 8n);
	const hash = new Uint32Array([0x67452301, 0xefcdab89, 0x98badcfe, 0x10325476, 0xc3d2e1f0]);
	const words = new Uint32Array(80);
	const rotate = (word: number, bits: number) => (word << bits) | (word >>> (32 - bits));

	for (let offset = 0; offset < data.length; offset += 64) {
		for (let i = 0; i < 16; i++) words[i] = view.getUint32(offset + 4 * i);
		for (let i = 16; i < 80; i++) words[i] = rotate(words[i - 3] ^ words[i - 8] ^ words[i - 14] ^ words[i - 16], 1);
		let [a, b, c, d, e] = hash;

		for (let i = 0; i < 80; i++) {
			let f: number;
			let k: number;

			if (i < 20) {
				f = (b & c) | (~b & d);
				k = 0x5a827999;
			} else if (i < 40) {
				f = b ^ c ^ d;
				k = 0x6ed9eba1;
			} else if (i < 60) {
				f = (b & c) | (b & d) | (c & d);
				k = 0x8f1bbcdc;
			} else {
				f = b ^ c ^ d;
				k = 0xca62c1d6;
			}

			// The unsigned shift keeps the low 32 bits of the sum.
			const next = (rotate(a, 5) + f + e + k + words[i]) >>> 0;
			[e, d, c, b, a] = [d, c, rotate(b, 30), a, next];
		}

		[a, b, c, d, e].forEach((word, i) => { hash[i] += word; });
	}

	const output = new DataView(new ArrayBuffer(20));
	hash.forEach((word, i) => output.setUint32(i * 4, word));
	return new Uint8Array(output.buffer);
}
