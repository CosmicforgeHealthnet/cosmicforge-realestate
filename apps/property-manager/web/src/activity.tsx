import { useState, useId, type ReactNode } from "react";
import { Activity, CalendarRange } from "lucide-react";
import type { Result } from "./models";
type Point = Result<"P056">["activity"][number];
const series = ["created", "completed"] as const;
const names = { created: "Created", completed: "Completed" };
const day = (s: string) =>
  new Date(s + "T00:00Z").toLocaleDateString(undefined, {
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  });
function totals(list: Point[], k: keyof typeof names) {
  return list.reduce((sum, p) => sum + p[k], 0);
}
type Props = {
  data?: Point[];
  go: (path: string) => void;
  children: ReactNode;
};
export function ActivityPanel({ data, go, children }: Props) {
  const [days, setDays] = useState(14);
  const [back, select] = useState(0);
  const id = useId();
  if (!data || data.length < days * 2)
    return (
      <section>
        {children}
        <p>Daily activity is unavailable.</p>
      </section>
    );
  const points = data.slice(-days),
    before = data.slice(-2 * days, -days);
  const index = days - 1 - back,
    selected = points[index];
  const max = Math.max(2, ...points.flatMap((p) => [p.created, p.completed]));
  const top = 2 * Math.ceil(max / 2);
  const x = (i: number) => (600 * i) / (days - 1);
  const y = (n: number) => 148 - (140 * n) / top;
  const open = (p: Point, k: keyof typeof names) =>
    go("work?" + k.toUpperCase() + "@" + p.day);
  return (
    <section className="activityPanel">
      <div className="activityChart">
        <div className="activityHead">
          <h2>
            <Activity />
            Task activity
          </h2>
          <label>
            <CalendarRange />
            <select
              aria-label="Task activity period"
              value={days}
              onChange={(e) => {
                setDays(Number(e.target.value));
                select(0);
              }}
            >
              {[7, 14, 30].map((n) => (
                <option key={n} value={n}>
                  {n} days
                </option>
              ))}
            </select>
          </label>
        </div>
        <div className="trendTotals">
          {series.map((k) => {
            const value = totals(points, k),
              diff = value - totals(before, k);
            return (
              <div key={k} className={k}>
                <span>{names[k]}</span>
                <strong>{value.toLocaleString()}</strong>
                <small>
                  {diff === 0
                    ? "Unchanged"
                    : (diff > 0 ? "+" : "") + diff.toLocaleString()}{" "}
                  vs prior {days} days
                </small>
              </div>
            );
          })}
        </div>
        <div className="plot">
          <div aria-hidden="true" className="yaxis">
            <span>{top}</span>
            <span>{top / 2}</span>
            <span>0</span>
          </div>
          <div className="chartBody">
            <svg
              viewBox="0 0 600 156"
              preserveAspectRatio="none"
              aria-hidden="true"
            >
              <defs>
                <linearGradient id={id} x1="0%" y1="0%" x2="0%" y2="100%">
                  <stop
                    offset="0%"
                    stopColor="var(--trend)"
                    stopOpacity=".22"
                  />
                  <stop
                    offset="100%"
                    stopColor="var(--trend)"
                    stopOpacity="0"
                  />
                </linearGradient>
              </defs>
              {[8, 78, 148].map((a) => (
                <path
                  key={a}
                  d={"M0 " + a + " H600"}
                  stroke="var(--border)"
                  vectorEffect="non-scaling-stroke"
                />
              ))}
              {series.map((k) => {
                const line = points
                  .map((p, i) => (i ? "L" : "M") + x(i) + " " + y(p[k]))
                  .join(" ");
                return (
                  <g key={k}>
                    {k === "completed" && (
                      <path
                        d={line + " L600 148 H0 Z"}
                        fill={"url(#" + id + ")"}
                      />
                    )}
                    <path
                      d={line}
                      fill="none"
                      stroke={k === "created" ? "var(--ochre)" : "var(--trend)"}
                      strokeWidth={2.6}
                      strokeDasharray={k === "created" ? "6 4" : undefined}
                      strokeLinejoin="round"
                      vectorEffect="non-scaling-stroke"
                    />
                  </g>
                );
              })}
              <path
                d={"M" + x(index) + " 0 V154"}
                stroke="var(--muted)"
                strokeDasharray="3 4"
                vectorEffect="non-scaling-stroke"
              />
            </svg>
            {series.map((k) => (
              <i
                key={k}
                aria-hidden="true"
                className={k}
                style={{
                  left: x(index) / 6 + "%",
                  top: y(selected[k]) / 1.56 + "%",
                }}
              />
            ))}
            <input
              aria-label="Explore daily task counts"
              aria-valuetext={
                day(selected.day) +
                ", " +
                selected.created +
                " created, " +
                selected.completed +
                " completed"
              }
              type="range"
              min={0}
              max={days - 1}
              value={index}
              onChange={(e) => select(days - 1 - Number(e.target.value))}
            />
          </div>
          <div className="xaxis">
            {[0, Math.floor(days / 2), days - 1].map((i) => (
              <span key={i}>{day(points[i].day)}</span>
            ))}
          </div>
        </div>
        <div className="activityHead readout">
          <b>{day(selected.day)} UTC</b>
          {series.map((k) => (
            <button key={k} onClick={() => open(selected, k)}>
              {names[k]} · {selected[k]} →
            </button>
          ))}
        </div>
        <details>
          <summary>Daily counts and definitions</summary>
          <p>
            Tasks created and completed in your current scope, by timestamp for
            each full UTC day. A task may have been created before the selected
            period. Select a count to view those records.
          </p>
          <table>
            <thead>
              <tr>
                <th scope="col">Date</th>
                <th scope="col">Created</th>
                <th scope="col">Completed</th>
              </tr>
            </thead>
            <tbody>
              {points
                .slice()
                .reverse()
                .map((p) => (
                  <tr key={p.day}>
                    <th scope="row">{day(p.day)}</th>
                    {series.map((k) => (
                      <td key={k}>
                        <button
                          aria-label={names[k] + " on " + p.day + ": " + p[k]}
                          onClick={() => open(p, k)}
                        >
                          {p[k]}
                        </button>
                      </td>
                    ))}
                  </tr>
                ))}
            </tbody>
          </table>
        </details>
      </div>
      <div className="taskStates">
        {children}
        <p>
          Current status across all dates. Select a status to open its tasks.
        </p>
      </div>
    </section>
  );
}
