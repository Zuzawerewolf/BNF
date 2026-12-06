"use client";

import {
  Legend,
  PolarAngleAxis,
  PolarGrid,
  PolarRadiusAxis,
  Radar,
  RadarChart,
  ResponsiveContainer,
  Tooltip,
} from "recharts";

export type RadarPoint = {
  label: string;
  field: string;
  player: number;
  group: number | null;
};

/** aim / positioning / utility na escala 0–100 do próprio Leetify. */
export function RatingRadar({
  data,
  playerName,
}: {
  data: RadarPoint[];
  playerName: string;
}) {
  return (
    <div className="h-80 w-full">
      <ResponsiveContainer>
        <RadarChart data={data} outerRadius="65%">
          <PolarGrid stroke="rgb(255 255 255 / 12%)" />
          <PolarAngleAxis
            dataKey="label"
            tick={{ fill: "#8b98aa", fontSize: 12 }}
          />
          <PolarRadiusAxis
            domain={[0, 100]}
            tick={{ fill: "#8b98aa", fontSize: 10 }}
            axisLine={false}
            angle={90}
          />
          <Radar
            name="Média do grupo"
            dataKey="group"
            stroke="#38bdf8"
            fill="#38bdf8"
            fillOpacity={0.15}
          />
          <Radar
            name={playerName}
            dataKey="player"
            stroke="#f5a524"
            fill="#f5a524"
            fillOpacity={0.35}
          />
          <Tooltip
            contentStyle={{
              background: "#121821",
              border: "1px solid #253042",
            }}
            formatter={(v) => (typeof v === "number" ? v.toFixed(1) : v)}
          />
          <Legend wrapperStyle={{ fontSize: 12 }} />
        </RadarChart>
      </ResponsiveContainer>
    </div>
  );
}
