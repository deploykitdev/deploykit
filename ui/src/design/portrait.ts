// A made-up person's head and shoulders on a 256 grid, standing on its
// bottom edge, drawn as SVG for data: URLs, since the page's CSP shows no
// other kind but its own files.
const figure = `<path d="M28 256c6-58 46-86 100-86s94 28 100 86z" fill="#3f5a6b"/>
<path d="M108 150h40v30c0 12-40 12-40 0z" fill="#d9a47f"/>
<ellipse cx="128" cy="112" rx="44" ry="52" fill="#e8b791"/>
<path d="M82 112c-6-48 22-74 50-74 34 0 52 26 46 70-8-22-24-34-46-36-18 10-34 20-50 40z" fill="#4a3426"/>`;

export function portrait(background = "#c9d6cf") {
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 256 256">
<rect width="256" height="256" fill="${background}"/>
${figure}
</svg>`;
  return `data:image/svg+xml,${encodeURIComponent(svg)}`;
}

/**
 * scene is a photo of her outdoors, width by height pixels, standing with
 * her middle at x, for the cropper: a picture that isn't square, with
 * someone off-centre to find.
 */
export function scene(width: number, height: number, x: number) {
  const s = (height * 0.55) / 256;
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}">
<rect width="${width}" height="${height}" fill="#cfe0ea"/>
<circle cx="${width * 0.2}" cy="${height * 0.22}" r="${height * 0.07}" fill="#f4e3b5"/>
<path d="M0 ${height * 0.62}Q${width * 0.3} ${height * 0.42} ${width * 0.6} ${height * 0.58}T${width} ${height * 0.5}V${height}H0z" fill="#9fb8a4"/>
<path d="M0 ${height * 0.8}Q${width * 0.45} ${height * 0.66} ${width} ${height * 0.78}V${height}H0z" fill="#7f9d86"/>
<rect x="${width * 0.12}" y="${height * 0.55}" width="${height * 0.03}" height="${height * 0.2}" fill="#6b5240"/>
<circle cx="${width * 0.12 + height * 0.015}" cy="${height * 0.52}" r="${height * 0.09}" fill="#5f7f62"/>
<g transform="translate(${x - 128 * s} ${height - 256 * s}) scale(${s})">${figure}</g>
</svg>`;
  return `data:image/svg+xml,${encodeURIComponent(svg)}`;
}
