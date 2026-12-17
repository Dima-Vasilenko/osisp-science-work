import {
  Area,
  AreaChart,
  CartesianGrid,
  Legend,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { formatTime } from '../utils/format'

export interface SeriesDef {
  key: string
  name: string
  color: string
  kind?: 'area' | 'line'
}

function tooltipFormatter(formatter?: (v: number) => string) {
  return (value: number | string, name: string) => {
    const n = typeof value === 'number' ? value : Number(value)
    return [formatter ? formatter(n) : String(value), name]
  }
}

export function TimeSeriesChart({
  data,
  series,
  height = 230,
  yFormatter,
  yDomain,
  legend = true,
}: {
  data: Record<string, number>[]
  series: SeriesDef[]
  height?: number
  yFormatter?: (v: number) => string
  yDomain?: [number | 'auto', number | 'auto']
  legend?: boolean
}) {
  const common = (
    <>
      <CartesianGrid stroke="#1a2532" strokeDasharray="3 3" vertical={false} />
      <XAxis
        dataKey="ts"
        type="number"
        scale="time"
        domain={['dataMin', 'dataMax']}
        tickFormatter={(v) => formatTime(v)}
        stroke="#5f7288"
        fontSize={11}
        minTickGap={40}
        tickLine={false}
      />
      <YAxis
        stroke="#5f7288"
        fontSize={11}
        width={58}
        tickLine={false}
        tickFormatter={(v) => (yFormatter ? yFormatter(Number(v)) : String(Math.round(Number(v))))}
        domain={yDomain as [number | 'auto', number | 'auto'] | undefined}
      />
      <Tooltip
        contentStyle={{
          background: '#0f151d',
          border: '1px solid #223041',
          borderRadius: 10,
          fontSize: 12,
        }}
        labelFormatter={(v) => formatTime(Number(v))}
        formatter={tooltipFormatter(yFormatter)}
      />
      {legend && <Legend wrapperStyle={{ fontSize: 12 }} />}
    </>
  )

  const hasArea = series.some((s) => (s.kind ?? 'area') === 'area')
  return (
    <div className="chart-wrap" style={{ height }}>
      <ResponsiveContainer width="100%" height="100%">
        {hasArea ? (
          <AreaChart data={data} margin={{ top: 6, right: 8, left: 0, bottom: 0 }}>
            {common}
            {series.map((s) =>
              (s.kind ?? 'area') === 'area' ? (
                <Area
                  key={s.key}
                  type="monotone"
                  dataKey={s.key}
                  name={s.name}
                  stroke={s.color}
                  fill={`${s.color}22`}
                  strokeWidth={1.8}
                  isAnimationActive={false}
                  dot={false}
                />
              ) : (
                <Line
                  key={s.key}
                  type="monotone"
                  dataKey={s.key}
                  name={s.name}
                  stroke={s.color}
                  strokeWidth={1.8}
                  dot={false}
                  isAnimationActive={false}
                />
              ),
            )}
          </AreaChart>
        ) : (
          <LineChart data={data} margin={{ top: 6, right: 8, left: 0, bottom: 0 }}>
            {common}
            {series.map((s) => (
              <Line
                key={s.key}
                type="monotone"
                dataKey={s.key}
                name={s.name}
                stroke={s.color}
                strokeWidth={1.8}
                dot={false}
                isAnimationActive={false}
              />
            ))}
          </LineChart>
        )}
      </ResponsiveContainer>
    </div>
  )
}
