// Architectural vignettes are drawn from the brand palette. No location photos.
const colors = [
  ["#ebd9b8", "#bb6d45", "#fbefdb", "#193e35", "#627959"],
  ["#cddfdc", "#d7a278", "#fdf4e7", "#1b4942", "#547c68"],
  ["#b9d1da", "#9b6749", "#ebdcc9", "#264655", "#467363"],
  ["#e6c6a9", "#aa6248", "#fff1d2", "#204237", "#416551"],
  ["#ddd6b9", "#85523d", "#faf2d9", "#153a2f", "#637854"],
  ["#c9ddcd", "#bd8f59", "#fef1d4", "#234835", "#718653"],
  ["#c9d5d9", "#a27254", "#fae7cd", "#1f3b3c", "#718573"],
  ["#edd8b6", "#a96647", "#fff5d8", "#274938", "#7b8b68"],
];
export function Facade({ id }: { id: number }) {
  const [sky, clay, wall, shade, leaf] = colors[id % 8],
    wide = id === 4 || id === 7,
    floors = wide ? 2 : 3 + (id % 3);
  return (
    <svg
      className="building"
      viewBox="0 0 400 180"
      preserveAspectRatio="xMidYMid slice"
      aria-hidden="true"
    >
      <rect width="400" height="180" fill={sky} />
      <circle cx={id % 2 ? 70 : 320} cy="48" r="32" fill="#fff3cd" />
      <path
        d="M0 113Q65 78 132 108T280 90T400 98V180H0"
        fill={leaf}
        opacity=".45"
      />
      <path d="M0 140Q82 91 174 124T400 102V180H0" fill={leaf} />
      <rect y="158" width="400" height="22" fill={shade} />
      {id !== 5 ? (
        <g transform={id % 2 ? "translate(400,0) scale(-1,1)" : ""}>
          <path d="M75 164V64L155 43V164" fill={clay} />
          <path d="M155 43L315 67V164H155" fill={wall} />
          <rect
            x="162"
            y={158 - floors * 27}
            width="98"
            height={floors * 27 + 6}
            fill={clay}
          />
          <rect
            x="114"
            y={158 - floors * 27}
            width="62"
            height={floors * 27 + 6}
            fill={wall}
          />
          {Array.from({ length: floors }, (_, i) => (
            <g key={i} transform={"translate(0 " + (140 - i * 27) + ")"}>
              <rect x="125" y="-2" width="40" height="23" fill={shade} />
              <rect x="143" y="-2" width="3" height="23" fill={wall} />
              <rect x="190" y="-2" width="60" height="22" fill={shade} />
              <path d="M210 -2V20M230 -2V20" stroke={clay} strokeWidth="3" />
              <path d="M109 -7H262V-2H109Z" fill={wall} />
              {i < 3 && (
                <>
                  <rect x="269" y="-2" width="36" height="21" fill={shade} />
                  <rect x="285" y="-2" width="3" height="21" fill={wall} />
                  <rect x="88" y="-2" width="14" height="21" fill={shade} />
                </>
              )}
              {wide && i === 1 && (
                <path d="M79 -8L158 -42L253 -8" fill={shade} />
              )}
            </g>
          ))}
        </g>
      ) : (
        <>
          <path d="M0 147Q210 90 400 143V180H0" fill="#a5a459" />
          <path d="M196 180L230 134L264 132L296 180" fill={clay} />
        </>
      )}
      {[42, 67, 334, 370].map((x, i) => (
        <g key={x} transform={"translate(" + x + " 0)"}>
          <ellipse
            cx="0"
            cy={108 + (i % 2) * 22}
            rx={18 + i * 2}
            ry={45 - i * 4}
            fill={i % 2 ? leaf : shade}
          />
          <path
            d="M0 168V100M0 138L-11 124M0 120L10 106"
            stroke={i % 2 ? shade : leaf}
            strokeWidth="3"
            fill="none"
          />
        </g>
      ))}
      <path d="M0 174L400 160V180H0" fill="#b68e59" />
    </svg>
  );
}
