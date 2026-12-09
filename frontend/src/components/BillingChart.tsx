import { Bar, BarChart, CartesianGrid, ReferenceLine, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import type { MonthStat } from "../lib/api";
import { fmtARS0, fmtCompact, fmtMonth } from "../lib/format";

type TooltipProps = { active?: boolean; payload?: { payload: MonthStat }[] };

function ChartTooltip({ active, payload }: TooltipProps) {
  if (!active || !payload?.length) return null;
  const m = payload[0].payload;
  return (
    <div className="card px-3 py-2 text-xs shadow-xl">
      <div className="mb-1 font-medium text-text">{fmtMonth(m.month)}</div>
      <div className="flex justify-between gap-6 text-subtext0">
        <span>Desde la app</span>
        <span className="num text-text">{fmtARS0(m.app)}</span>
      </div>
      <div className="flex justify-between gap-6 text-subtext0">
        <span>Importado de ARCA</span>
        <span className="num text-text">{fmtARS0(m.external)}</span>
      </div>
      <div className="mt-1 flex justify-between gap-6 border-t border-surface0 pt-1 font-medium">
        <span>Total</span>
        <span className="num text-green">{fmtARS0(m.total)}</span>
      </div>
    </div>
  );
}

export function BillingChart({ months, average, monthlyCap, height = 240 }: { months: MonthStat[]; average?: number; monthlyCap?: number; height?: number }) {
  return (
    <div style={{ height }}>
      <ResponsiveContainer width="100%" height="100%">
        <BarChart data={months} margin={{ top: 10, right: 8, left: 0, bottom: 0 }} barCategoryGap="22%">
          <CartesianGrid vertical={false} stroke="var(--ctp-surface0)" strokeDasharray="3 3" />
          <XAxis
            dataKey="month"
            tickFormatter={fmtMonth}
            tick={{ fill: "var(--ctp-overlay1)", fontSize: 11 }}
            axisLine={{ stroke: "var(--ctp-surface1)" }}
            tickLine={false}
          />
          <YAxis
            tickFormatter={(v: number) => fmtCompact(v)}
            tick={{ fill: "var(--ctp-overlay1)", fontSize: 11, fontFamily: "var(--font-mono)" }}
            axisLine={false}
            tickLine={false}
            width={64}
          />
          <Tooltip content={<ChartTooltip />} cursor={{ fill: "var(--ctp-surface0)", opacity: 0.4 }} />
          {monthlyCap ? (
            <ReferenceLine y={monthlyCap} stroke="var(--ctp-peach)" strokeDasharray="4 4" strokeOpacity={0.7} />
          ) : null}
          {average ? <ReferenceLine y={average} stroke="var(--ctp-overlay2)" strokeDasharray="2 4" /> : null}
          <Bar dataKey="external" stackId="a" fill="var(--ctp-surface2)" radius={[0, 0, 0, 0]} />
          <Bar dataKey="app" stackId="a" fill="var(--ctp-green)" radius={[4, 4, 0, 0]} />
        </BarChart>
      </ResponsiveContainer>
    </div>
  );
}

export function ChartLegend({ hasCap }: { hasCap?: boolean }) {
  return (
    <div className="flex flex-wrap items-center gap-4 text-xs text-subtext0">
      <span className="flex items-center gap-1.5">
        <span className="size-2.5 rounded-sm bg-green" /> Emitidas en la app
      </span>
      <span className="flex items-center gap-1.5">
        <span className="size-2.5 rounded-sm bg-surface2" /> Importadas de ARCA
      </span>
      <span className="flex items-center gap-1.5">
        <span className="h-0 w-4 border-t-2 border-dotted border-overlay2" /> Promedio
      </span>
      {hasCap && (
        <span className="flex items-center gap-1.5">
          <span className="h-0 w-4 border-t-2 border-dashed border-peach" /> Tope mensual (tope anual / 12)
        </span>
      )}
    </div>
  );
}
