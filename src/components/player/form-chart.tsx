"use client";

import {
  CartesianGrid,
  Line,
  LineChart,
  ReferenceLine,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";

export type FormPoint = {
  date: string;
  map: string;
  rating: number | null;
  avg5: number | null;
  outcome: "win" | "loss" | "tie" | null;
};

const OUTCOME_COLOR = { win: "#22c55e", loss: "#ef4444", tie: "#8b98aa" };

/** leetify_rating por partida do /matches, em ordem cronológica, com média móvel de 5. */
export function FormChart({ data }: { data: FormPoint[] }) {
  return (
    <div className="h-64 w-full">
      <ResponsiveContainer>
        <LineChart
          data={data}
          margin={{ top: 8, right: 8, bottom: 0, left: -8 }}
        >
          <CartesianGrid stroke="rgb(255 255 255 / 6%)" vertical={false} />
          <XAxis
            dataKey="date"
            tick={{ fill: "#8b98aa", fontSize: 10 }}
            minTickGap={24}
          />
          <YAxis tick={{ fill: "#8b98aa", fontSize: 10 }} width={52} />
          <ReferenceLine
            y={0}
            stroke="rgb(255 255 255 / 25%)"
            strokeDasharray="3 3"
          />
          <Tooltip
            contentStyle={{
              background: "#121821",
              border: "1px solid #253042",
            }}
            labelFormatter={(_, p) => {
              const pt = p?.[0]?.payload as FormPoint | undefined;
              return pt ? `${pt.date} · ${pt.map}` : "";
            }}
            formatter={(v, name) => [
              typeof v === "number" ? v.toFixed(4) : "—",
              name === "avg5" ? "Média móvel (5)" : "leetify_rating",
            ]}
          />
          <Line
            dataKey="rating"
            stroke="#f5a524"
            strokeOpacity={0.5}
            strokeWidth={1.5}
            isAnimationActive={false}
            connectNulls
            dot={(props) => {
              const { cx, cy, payload, index } = props as {
                cx?: number;
                cy?: number;
                index: number;
                payload: FormPoint;
              };
              if (
                cx === undefined ||
                cy === undefined ||
                payload.rating === null
              ) {
                return <g key={index} />;
              }
              return (
                <circle
                  key={index}
                  cx={cx}
                  cy={cy}
                  r={3}
                  fill={
                    payload.outcome ? OUTCOME_COLOR[payload.outcome] : "#8b98aa"
                  }
                />
              );
            }}
          />
          <Line
            dataKey="avg5"
            stroke="#38bdf8"
            strokeWidth={2}
            dot={false}
            isAnimationActive={false}
            connectNulls
          />
        </LineChart>
      </ResponsiveContainer>
    </div>
  );
}
