// graphExport.ts — take the correlation graph out of the application.
//
// The graph is rendered as SVG, so an export is a serialization, not a second
// renderer: what the user sees is what lands in the file. Two details matter:
//
//   - the application canvas is dark, so the exported image gets an explicit
//     background rect: without it the file is dark-on-dark in a browser and
//     the labels look like they disappeared;
//   - the SVG is namespaced and self-contained (no CSS file, no fonts loaded
//     from the app), so it opens on a workstation that has never seen SSSD
//     Inspector.
const SVG_NS = 'http://www.w3.org/2000/svg';

/** Background painted behind an exported graph, matching the app canvas. */
const EXPORT_BACKGROUND = '#0f1115';

export interface GraphExport {
  markup: string;
  width: number;
  height: number;
}

/**
 * Serialize the live <svg> into a standalone document plus its size.
 *
 * Returns null when there is nothing to export, so the caller can say so
 * instead of saving an empty file.
 */
export function prepareGraphExport(svg: SVGSVGElement | null): GraphExport | null {
  if (!svg) {
    return null;
  }
  const box = viewBoxOf(svg);
  const clone = svg.cloneNode(true) as SVGSVGElement;
  clone.setAttribute('xmlns', SVG_NS);
  clone.setAttribute('xmlns:xlink', 'http://www.w3.org/1999/xlink');
  // Intrinsic size: some engines refuse to rasterize an SVG that only has a
  // viewBox.
  clone.setAttribute('width', String(box.width));
  clone.setAttribute('height', String(box.height));

  const background = document.createElementNS(SVG_NS, 'rect');
  background.setAttribute('x', String(box.x));
  background.setAttribute('y', String(box.y));
  background.setAttribute('width', String(box.width));
  background.setAttribute('height', String(box.height));
  background.setAttribute('fill', EXPORT_BACKGROUND);
  clone.insertBefore(background, clone.firstChild);

  return {
    markup: new XMLSerializer().serializeToString(clone),
    width: box.width,
    height: box.height,
  };
}

/** viewBox as rounded pixels; the component always sets one, this guards DOM drift. */
function viewBoxOf(svg: SVGSVGElement): { x: number; y: number; width: number; height: number } {
  const parts = (svg.getAttribute('viewBox') ?? '').split(/[\s,]+/).map(Number);
  if (parts.length !== 4 || parts.some((n) => !Number.isFinite(n))) {
    return { x: 0, y: 0, width: 800, height: 600 };
  }
  return {
    x: parts[0],
    y: parts[1],
    width: Math.max(1, Math.round(parts[2])),
    height: Math.max(1, Math.round(parts[3])),
  };
}

/** Hand a file to the browser's download machinery. */
export function downloadBlob(filename: string, blob: Blob): void {
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = filename;
  anchor.rel = 'noopener';
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  // Revoke on the next tick: revoking synchronously cancels the download in
  // some browsers.
  setTimeout(() => URL.revokeObjectURL(url), 0);
}

/** Rasterize a prepared export through a canvas. */
export async function svgToPng(prepared: GraphExport): Promise<Blob> {
  const image = new Image();
  await new Promise<void>((resolve, reject) => {
    image.onload = () => resolve();
    image.onerror = () => reject(new Error('the graph could not be rendered as an image'));
    image.src = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(prepared.markup)}`;
  });

  const canvas = document.createElement('canvas');
  canvas.width = prepared.width;
  canvas.height = prepared.height;
  const context = canvas.getContext('2d');
  if (!context) {
    throw new Error('this environment cannot encode a PNG');
  }
  context.drawImage(image, 0, 0, prepared.width, prepared.height);
  return await new Promise<Blob>((resolve, reject) => {
    canvas.toBlob((blob) => {
      if (blob) {
        resolve(blob);
      } else {
        reject(new Error('PNG encoding failed'));
      }
    }, 'image/png');
  });
}
