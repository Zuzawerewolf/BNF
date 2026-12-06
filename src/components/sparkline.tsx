/** Mini gráfico do leetify_rating das últimas partidas (SVG puro, sem JS no cliente). */
export function Sparkline({
  values,
  width = 120,
  height = 32,
}: {
  values: number[];
  width?: number;
  height?: number;
}) {
  if (values.length < 2) return null;
  const min = Math.min(...values, 0);
  const max = Math.max(...values, 0);
  const span = max - min || 1;
  const x = (i: number) => (i / (values.length - 1)) * width;
  const y = (v: number) => height - ((v - min) / span) * height;
  const points = values.map((v, i) => `${x(i)},${y(v)}`).join(" ");
  return (
    <svg
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      role="img"
      aria-label={`Leetify rating nas últimas ${values.length} partidas`}
      className="overflow-visible"
    >
      {/* linha do zero: acima = partida boa, abaixo = ruim */}
      <line
        x1={0}
        x2={width}
        y1={y(0)}
        y2={y(0)}
        className="stroke-border"
        strokeDasharray="2 3"
      />
      <polyline
        points={points}
        fill="none"
        className="stroke-primary"
        strokeWidth={2}
        strokeLinejoin="round"
        strokeLinecap="round"
      />
      {values.map((v, i) => (
        <circle
          key={i}
          cx={x(i)}
          cy={y(v)}
          r={2}
          className={v >= 0 ? "fill-win" : "fill-loss"}
        />
      ))}
    </svg>
  );
}
