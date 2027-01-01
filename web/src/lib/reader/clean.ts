// Cleaning is the first wall. The page policy is the second, and the closed frame is the third.
// Each wall must hold on its own.
import { addressText, cleanCss, relativeAddress } from './css.js';

const html = 'http://www.w3.org/1999/xhtml';
const svg = 'http://www.w3.org/2000/svg';
const math = 'http://www.w3.org/1998/Math/MathML';
const xlink = 'http://www.w3.org/1999/xlink';
const ops = 'http://www.idpf.org/2007/ops';
const xml = 'http://www.w3.org/XML/1998/namespace';
const words = (list: string) => new Set(list.split(/\s+/));
const htmlTags = words('html head body title style link meta a abbr address article aside b bdi bdo big blockquote br caption center cite code col colgroup dd del details dfn div dl dt em figcaption figure footer h1 h2 h3 h4 h5 h6 header hgroup hr i img ins kbd li main mark nav ol p picture pre q rb rp rt rtc ruby s samp section small span strike strong sub summary sup table tbody td tfoot th thead time tr tt u ul var wbr');
const svgTags = words('svg a g defs symbol use image title desc style path rect circle ellipse line polyline polygon text tspan textpath lineargradient radialgradient stop pattern clippath mask marker filter feblend fecolormatrix fecomponenttransfer fecomposite feflood fegaussianblur femerge femergenode feoffset fetile feturbulence foreignobject');
const mathTags = words('math mrow mi mn mo ms mtext mspace msqrt mroot mfrac mstyle merror mpadded mphantom mfenced menclose msub msup msubsup munder mover munderover mmultiscripts mprescripts none mtable mtr mtd mlabelledtr semantics');
const drop = words('script iframe frame frameset embed applet base input select textarea source track template portal animate set animatetransform animatemotion handler listener annotation annotation-xml');
const common = words('id class title lang dir role style aria-label aria-labelledby aria-describedby aria-hidden tabindex hidden');
const htmlAttrs = words('alt width height colspan rowspan scope headers span start reversed value type open datetime charset name content rel media align valign bgcolor border cellpadding cellspacing clear color face size nowrap compact noshade');
const svgAttrs = words('viewbox preserveaspectratio x y x1 x2 y1 y2 cx cy r rx ry width height d points dx dy rotate transform opacity fill fill-opacity fill-rule stroke stroke-width stroke-linecap stroke-linejoin stroke-opacity stroke-dasharray stroke-dashoffset stroke-miterlimit color stop-color stop-opacity offset gradientunits gradienttransform spreadmethod patternunits patterncontentunits patterntransform text-anchor dominant-baseline font-size font-family font-weight clip-path clip-rule mask filter marker-start marker-mid marker-end');
const mathAttrs = words('display mathvariant mathsize mathcolor mathbackground stretchy symmetric fence separator accent accentunder align columnalign rowalign columnspan rowspan linethickness notation');
const svgPaint = words('fill stroke clip-path mask filter marker-start marker-mid marker-end');
const forbidden = /[\u0000-\u0008\u000b\u000c\u000e-\u001f\ufffe\uffff]/g;

export function clean(doc: Document | DocumentFragment): void {
	// The walker records children before an unknown wrapper is replaced by its contents.
	const visit = (parent: Node) => {
		for (const node of Array.from(parent.childNodes)) {
			if (node.nodeType === 3 || node.nodeType === 4) {
				node.nodeValue = (node.nodeValue ?? '').replace(forbidden, '');
				continue;
			}

			if (node.nodeType === 7) {
				const pi = node as ProcessingInstruction;
				const type = /\btype\s*=\s*(['"])text\/css\1/i.test(pi.data);
				const href = /\bhref\s*=\s*(['"])(.*?)\1/i.exec(pi.data)?.[2];
				const safe = href && addressText(href);

				if (pi.target !== 'xml-stylesheet' || !type || !safe || !relativeAddress(safe) || /["'<>]/.test(safe)) {
					pi.remove();
				} else {
					pi.data = 'type="text/css" href="' + safe + '"';
				}

				continue;
			}

			if (node.nodeType !== 1) {
				parent.removeChild(node);
				continue;
			}

			const el = node as Element;
			const tag = el.localName.toLowerCase();
			const ns = el.namespaceURI;
			const tags = ns === html ? htmlTags : ns === svg ? svgTags : ns === math ? mathTags : undefined;

			if (drop.has(tag) ||
				(tag === 'link' && el.getAttribute('rel')?.trim().toLowerCase() !== 'stylesheet') ||
				(tag === 'meta' && !el.hasAttribute('charset') && el.getAttribute('name')?.toLowerCase() !== 'viewport')) {
				el.remove();
				continue;
			}

			if (!tags?.has(tag)) {
				visit(el);
				el.replaceWith(...el.childNodes);
				continue;
			}

			el.removeAttribute('data-outside');

			for (const attr of Array.from(el.attributes)) {
				const name = attr.localName.toLowerCase();
				const value = attr.value.replace(forbidden, '');
				const plain = attr.namespaceURI === null;
				const href = name === 'href' && (plain || attr.namespaceURI === xlink);
				const picture = (ns === html && tag === 'img' && plain && name === 'src') || (ns === svg && tag === 'image' && href);

				if (picture || (tag === 'link' && href) || (ns === svg && tag === 'use' && href) || (tag === 'a' && href)) {
					const address = addressText(value);
					const fragmentOnly = ns === svg && (tag === 'use' || tag === 'a');
					if (ns === html && tag === 'a' && /^(?:https?|mailto):/i.test(address)) {
						el.setAttribute('data-outside', address);
						el.setAttribute('role', 'link');
						el.setAttribute('tabindex', '0');
						el.removeAttributeNode(attr);
					} else if ((fragmentOnly ? address.startsWith('#') : relativeAddress(address)) ||
						(picture && /^data:image\//i.test(address))) {
						if (ns === svg && tag === 'image' && plain) {
							// Foliate replaces the XLink form of an SVG picture address.
							el.removeAttributeNode(attr);
							el.setAttributeNS(xlink, 'xlink:href', address);
						} else {
							attr.value = address;
						}
					} else {
						el.removeAttributeNode(attr);
					}

					continue;
				}

				// An img with name="fonts" would replace document.fonts for our own code. Only anchors keep names: they, and every id, never
				// become a property of the document. So a chapter with id="title" or id="body" stays a good target for links.
				const named = name !== 'name' || tag === 'a' || tag === 'meta';
				const local = ns === html ? htmlAttrs : ns === svg ? svgAttrs : mathAttrs;

				if (named && plain && (common.has(name) || local.has(name))) {
					if (name === 'style') attr.value = cleanCss(value);
					else if (ns === svg && svgPaint.has(name) && !/^(?:[-#\w.,% ()]+)$/u.test(value)) el.removeAttributeNode(attr);
					else if (ns === svg && svgPaint.has(name) && /\(/.test(value) &&
						!/^(?:url\(\s*#[\w.-]+\s*\)|(?:rgba?|hsla?)\([\d.,% /-]+\))$/i.test(value)) el.removeAttributeNode(attr);
					else attr.value = value;
				} else if ((attr.namespaceURI === xml && name === 'lang') || (attr.namespaceURI === ops && name === 'type')) {
					// epub:type="noteref" does nothing by itself, but the style sheets of many books ask for it.
					attr.value = value;
				} else {
					el.removeAttributeNode(attr);
				}
			}

			if (tag === 'style') el.textContent = cleanCss(el.textContent ?? '');
			else visit(el);
		}
	};

	visit(doc);
}
