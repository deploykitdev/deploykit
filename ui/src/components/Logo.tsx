import { useId, type SVGProps } from "react";

// The masters, and when to use which, are in brand/ at the root of the repo;
// these draw the same paths.

const tile = "M20.4 0H43.6C57.52 0 64 6.48 64 20.4V43.6C64 57.52 57.52 64 43.6 64H20.4C6.48 64 0 57.52 0 43.6V20.4C0 6.48 6.48 0 20.4 0Z";
const mark = "M19.53 52.13A22 22 0 1 1 44.47 52.13L32 39.66ZM32 28.34L44.32 40.66A14 14 0 1 0 19.68 40.66Z";
// smallTile and smallMark are cut for 20px and under, where the full mark's
// counters close up.
const smallTile = "M19.2 0H44.8C57.9 0 64 6.1 64 19.2V44.8C64 57.9 57.9 64 44.8 64H19.2C6.1 64 0 57.9 0 44.8V19.2C0 6.1 6.1 0 19.2 0Z";
const smallMark = "M18.1 55.56A24 24 0 1 1 45.9 55.56L32 41.66ZM32 30.34L45.78 44.13A16 16 0 1 0 18.22 44.13Z";

// The tile keeps its blue; the word takes the text colour, so set one
// (text-zinc-950 on light, text-white on dark).
export function Logo(props: SVGProps<SVGSVGElement>) {
  return (
    <svg viewBox="52 46.4 386.6 72" role="img" aria-label="deploykit" {...props}>
      <g transform="translate(52 46.4) scale(1.125)">
        <path d={tile} fill="#1C398E" />
        <path d={mark} fill="#FFFFFF" fillRule="evenodd" />
      </g>
      <g fill="currentColor">
      <path d="M145 107.036V57.8325H161.979C177.918 57.8325 186.858 66.703 186.858 82.5035C186.858 98.2347 178.056 107.036 162.394 107.036H145ZM155.534 98.1654H161.979C171.473 98.1654 175.977 93.1065 175.977 82.4342C175.977 71.7619 171.473 66.703 161.979 66.703H155.534V98.1654Z" />
      <path d="M208.033 107.867C196.668 107.867 189.322 100.175 189.322 88.4628C189.322 76.751 196.668 69.0586 207.964 69.0586C218.983 69.0586 226.19 76.6817 226.19 89.1558V91.2348H200.064C200.341 97.1253 203.459 99.9666 208.241 99.9666C211.706 99.9666 214.201 98.5113 215.171 95.4621L225.636 96.0858C223.626 103.501 216.973 107.867 208.033 107.867ZM200.064 84.8591H215.518C215.24 79.4537 212.26 76.751 207.964 76.751C203.598 76.751 200.618 79.7309 200.064 84.8591Z" />
      <path d="M229.149 117.43V69.8902H239.129L239.267 75.4342C241.415 71.2762 245.435 69.0586 250.286 69.0586C260.681 69.0586 265.948 77.5826 265.948 88.4628C265.948 99.3429 260.612 107.867 250.217 107.867C245.573 107.867 241.554 105.58 239.544 101.838V117.43H229.149ZM247.375 99.8973C252.226 99.8973 255.276 95.5314 255.276 88.4628C255.276 81.3941 252.226 77.0282 247.375 77.0282C242.524 77.0282 239.544 80.9783 239.544 88.4628C239.544 95.9472 242.455 99.8973 247.375 99.8973Z" />
      <path d="M278.97 107.036C272.871 107.036 269.268 104.195 269.268 97.3338V57.8325H279.663V96.225C279.663 98.4426 280.702 99.2743 282.643 99.2743H285.138V107.036H278.97Z" />
      <path transform="translate(1.20 0)" d="M303.69 107.867C292.325 107.867 284.84 100.244 284.84 88.4628C284.84 76.751 292.325 69.0586 303.69 69.0586C315.055 69.0586 322.54 76.751 322.54 88.4628C322.54 100.244 315.055 107.867 303.69 107.867ZM303.69 99.8973C308.888 99.8973 311.868 95.67 311.868 88.4628C311.868 81.2555 308.888 77.0282 303.69 77.0282C298.493 77.0282 295.513 81.2555 295.513 88.4628C295.513 95.67 298.493 99.8973 303.69 99.8973Z" />
      <path transform="translate(1.20 0)" d="M327.243 117.43V109.668H332.163C334.52 109.668 335.49 109.114 336.183 107.312L336.945 105.164H334.104L321.075 69.8896H331.678L340.202 95.4616L348.172 69.8896H358.775L344.499 110.569C342.836 115.489 339.925 117.43 334.312 117.43H327.243Z" />
      <path transform="translate(0.60 0)" d="M360.658 107.036V57.8325H371.053V85.1369L384.844 69.8908H397.318L382.903 85.2062L397.734 107.036H386.368L376.181 91.0968L371.053 96.5715V107.036H360.658Z" />
      <path transform="translate(1.60 0)" d="M398.403 65.3161V57H409.144V65.3161H398.403ZM398.611 107.035V69.8899H409.006V107.035H398.611Z" />
      <path transform="translate(1.60 0)" d="M427.991 107.035C420.299 107.035 416.834 103.639 416.834 95.8778V77.6517H410.874V69.8901H416.834V61.1582H427.229V69.8901H437V77.6517H427.229V94.6304C427.229 98.234 428.753 99.2735 431.802 99.2735H437V107.035H427.991Z" />
      </g>
    </svg>
  );
}

// LogoMark is the tile alone, size px square. On the dark theme the blue
// tile is only about 1.9:1 against the page, so it gets a 1px inner rim of
// white at 12% (brand/README.md, The logo).
export function LogoMark({ size = 32, ...props }: { size?: number } & SVGProps<SVGSVGElement>) {
  const small = size <= 20;
  const clip = useId();
  const outline = small ? smallTile : tile;
  return (
    <svg viewBox="0 0 64 64" width={size} height={size} role="img" aria-label="deploykit" {...props}>
      <path d={outline} fill="#1C398E" />
      <path d={small ? smallMark : mark} fill="#FFFFFF" fillRule="evenodd" />
      <clipPath id={clip}>
        <path d={outline} />
      </clipPath>
      {/* Twice 1px wide, centred on the edge and clipped to the tile, so 1px shows inside. */}
      <path d={outline} fill="none" stroke="#FFFFFF" strokeOpacity={0.12} strokeWidth={128 / size} clipPath={`url(#${clip})`} className="hidden dark:inline" />
    </svg>
  );
}
