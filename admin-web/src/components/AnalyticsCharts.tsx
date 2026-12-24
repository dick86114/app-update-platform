import type { AnalyticsAdoption, AnalyticsDailyPoint } from '../api/types';
import {
  adoptionDayOffset,
  adoptionRelativeDayLabel,
  comparePlatforms,
  formatCount,
  formatPercent,
  offsetMarkerLabel,
  widthRatio,
} from '../lib/analytics';
import { platformLabel, versionLabel } from '../lib/format';

export type TrendMetric = 'active' | 'updates' | 'downloads' | 'checks';

export const TREND_METRICS: Array<{ key: TrendMetric; label: string; unit: string }> = [
  { key: 'active', label: '活跃', unit: '活跃设备' },
  { key: 'updates', label: '更新', unit: '更新次数' },
  { key: 'downloads', label: '下载', unit: '下载请求' },
  { key: 'checks', label: '检查', unit: '检查请求' },
];

export function trendMetricLabel(metric: TrendMetric): string {
  return TREND_METRICS.find((item) => item.key === metric)?.label ?? metric;
}

export function trendMetricUnit(metric: TrendMetric): string {
  return TREND_METRICS.find((item) => item.key === metric)?.unit ?? metric;
}

/** Horizontal share bar used inside tables (aria-hidden; numbers stay readable as text). */
export function ShareBar({ value, max = 1 }: { value: number; max?: number }) {
  return (
    <span className="bar-track" aria-hidden="true">
      <span className="bar-fill" style={{ width: widthRatio(value, max) }} />
    </span>
  );
}

interface TrendSeries {
  key: string;
  label: string;
  tone: string;
  values: number[];
}

function valueForMetric(point: AnalyticsDailyPoint, metric: TrendMetric): number {
  switch (metric) {
    case 'updates':
      return point.updates;
    case 'downloads':
      return point.downloads;
    case 'checks':
      return point.checks;
    default:
      return point.active;
  }
}

function buildTrendSeries(points: AnalyticsDailyPoint[], metric: TrendMetric): TrendSeries[] {
  if (metric !== 'active') {
    return [
      {
        key: metric,
        label: trendMetricUnit(metric),
        tone: 'single',
        values: points.map((point) => valueForMetric(point, metric)),
      },
    ];
  }
  const platformKeys = new Set<string>();
  for (const point of points) {
    for (const key of Object.keys(point.byPlatform)) platformKeys.add(key);
  }
  const ordered = [...platformKeys].sort(comparePlatforms);
  if (ordered.length === 0) {
    return [
      {
        key: 'active',
        label: '活跃设备',
        tone: 'single',
        values: points.map((point) => point.active),
      },
    ];
  }
  return ordered.map((platform) => ({
    key: platform,
    label: platformLabel(platform),
    tone: platform === 'mac' ? 'mac' : platform === 'android' ? 'android' : 'other',
    values: points.map((point) => point.byPlatform[platform] ?? 0),
  }));
}

interface DailyTrendChartProps {
  points: AnalyticsDailyPoint[];
  metric: TrendMetric;
  title?: string;
}

/**
 * Hand-rolled CSS stacked bar chart for daily activity / updates / downloads /
 * checks, with peak/range summary as accessible text and a <details> data table.
 */
export function DailyTrendChart({ points, metric, title }: DailyTrendChartProps) {
  const series = buildTrendSeries(points, metric);
  const totals = points.map((_, idx) =>
    series.reduce((sum, item) => sum + (item.values[idx] ?? 0), 0),
  );
  const maxValue = totals.reduce((max, value) => Math.max(max, value), 0);
  const unit = trendMetricUnit(metric);
  const heading = title ?? `每日${trendMetricLabel(metric)}趋势`;

  if (points.length === 0) {
    return (
      <div className="chart-block">
        <p className="chart-empty">暂无{trendMetricLabel(metric)}趋势数据。</p>
      </div>
    );
  }

  const firstDate = points[0].date;
  const lastDate = points[points.length - 1].date;
  const latestTotal = totals[totals.length - 1] ?? 0;
  const ariaLabel =
    `${heading}图：${points.length} 天（${firstDate} 至 ${lastDate}），` +
    `峰值 ${formatCount(maxValue)} ${unit}，最后一日 ${formatCount(latestTotal)} ${unit}；` +
    '可在下方「查看每日数据表」读取逐日数值。';

  return (
    <div className="chart-block">
      <div className="chart-legend" aria-hidden="true">
        {series.map((item) => (
          <span className="legend-item" key={item.key}>
            <span className={`legend-swatch tone-bg-${item.tone}`} />
            {item.label}
          </span>
        ))}
        <span className="legend-peak">峰值 {formatCount(maxValue)} {unit}</span>
      </div>
      <div
        className={`chart-bars ${points.length > 60 ? 'dense' : ''}`}
        role="img"
        aria-label={ariaLabel}
      >
        {points.map((point, idx) => {
          const total = totals[idx] ?? 0;
          const tooltip =
            `${point.date}：${formatCount(total)} ${unit}` +
            (metric === 'active'
              ? '（' +
                series
                  .map((item) => `${item.label} ${formatCount(item.values[idx] ?? 0)}`)
                  .join('，') +
                '）'
              : '');
          return (
            <div className="chart-col" key={point.date} title={tooltip}>
              {series.map((item) => {
                const value = item.values[idx] ?? 0;
                if (value <= 0 || maxValue <= 0) return null;
                return (
                  <span
                    key={item.key}
                    className={`chart-seg tone-bg-${item.tone}`}
                    style={{ height: `${Math.max(0, (value / maxValue) * 100)}%` }}
                  />
                );
              })}
            </div>
          );
        })}
      </div>
      <div className="chart-axis" aria-hidden="true">
        <span>{firstDate}</span>
        <span>峰值 {formatCount(maxValue)}</span>
        <span>{lastDate}</span>
      </div>
      <details className="chart-table">
        <summary>查看每日数据表</summary>
        <div className="table-scroll chart-table-scroll">
          <table>
            <caption className="visually-hidden">
              {heading}逐日数据（{firstDate} 至 {lastDate}）
            </caption>
            <thead>
              <tr>
                <th scope="col">日期</th>
                {series.map((item) => (
                  <th scope="col" key={item.key}>
                    {item.label}
                  </th>
                ))}
                {series.length > 1 ? <th scope="col">合计</th> : null}
              </tr>
            </thead>
            <tbody>
              {points.map((point, idx) => (
                <tr key={point.date}>
                  <th scope="row">{point.date}</th>
                  {series.map((item) => (
                    <td key={item.key}>{formatCount(item.values[idx] ?? 0)}</td>
                  ))}
                  {series.length > 1 ? <td>{formatCount(totals[idx] ?? 0)}</td> : null}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </details>
    </div>
  );
}

interface AdoptionCurveChartProps {
  adoption: AnalyticsAdoption;
}

/** Inline SVG chart (bars = active installs on that version, line = platform share). */
export function AdoptionCurveChart({ adoption }: AdoptionCurveChartProps) {
  const points = adoption.dailyInstalls;
  if (points.length === 0) {
    return (
      <div className="chart-block">
        <p className="chart-empty">暂无发布后每日采用数据。</p>
      </div>
    );
  }

  const width = 640;
  const height = 220;
  const margin = { top: 18, right: 48, bottom: 36, left: 46 };
  const plotWidth = width - margin.left - margin.right;
  const plotHeight = height - margin.top - margin.bottom;
  const maxInstalls = Math.max(1, ...points.map((point) => point.installs));
  const maxShare = Math.max(0.0001, ...points.map((point) => point.share));
  const step = plotWidth / points.length;
  const barWidth = Math.max(2, Math.min(40, step * 0.62));
  const baseline = margin.top + plotHeight;

  const barGeometry = points.map((point, idx) => {
    const barHeight = (Math.max(0, point.installs) / maxInstalls) * plotHeight;
    const x = margin.left + idx * step + (step - barWidth) / 2;
    return {
      x,
      y: baseline - barHeight,
      height: barHeight,
      width: barWidth,
    };
  });
  const linePoints = points.map((point, idx) => {
    const cx = margin.left + idx * step + step / 2;
    const cy = baseline - (Math.max(0, point.share) / maxShare) * plotHeight;
    return { x: cx, y: cy };
  });
  const polyline = linePoints.map((p) => `${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(' ');
  const pointOffsets = points.map((_, idx) => adoptionDayOffset(adoption, idx));
  const markers = pointOffsets
    .map((offset, idx) => ({ label: offsetMarkerLabel(offset), index: idx }))
    .filter((item): item is { label: string; index: number } => item.label !== null);

  const peakInstalls = Math.max(...points.map((point) => point.installs));
  const versionText = `${versionLabel(adoption.version)}（${platformLabel(adoption.platform)}）`;
  const startOffset = pointOffsets[0];
  const windowNote =
    startOffset !== null && startOffset > 0 ? `（窗口自发布后 D${startOffset} 起）` : '';
  const ariaLabel =
    `${versionText}发布后采用曲线：${points.length} 天数据${windowNote}，最高活跃设备 ${formatCount(peakInstalls)} 台；` +
    `发布后 24 小时占比 ${formatPercent(adoption.share24h)}，7 天占比 ${formatPercent(adoption.share7d)}；` +
    '可在下方「查看采用数据表」读取逐日数值。';

  return (
    <div className="chart-block">
      <div className="chart-legend" aria-hidden="true">
        <span className="legend-item">
          <span className="legend-swatch tone-bg-single" />
          活跃设备数（柱）
        </span>
        <span className="legend-item">
          <span className="legend-swatch legend-line-swatch" />
          平台占比（线）
        </span>
        <span className="legend-peak">
          峰值 {formatCount(maxInstalls)} 台 · 占比上限 {formatPercent(maxShare)}
        </span>
      </div>
      <svg
        className="adoption-svg"
        viewBox={`0 0 ${width} ${height}`}
        role="img"
        aria-label={ariaLabel}
        preserveAspectRatio="xMidYMid meet"
      >
        <title>{versionText} 版本采用曲线</title>
        {[0, 0.5, 1].map((fraction) => {
          const y = margin.top + plotHeight * (1 - fraction);
          return (
            <g key={fraction}>
              <line
                x1={margin.left}
                x2={width - margin.right}
                y1={y}
                y2={y}
                className="svg-grid"
              />
              <text x={margin.left - 6} y={y + 4} textAnchor="end" className="svg-axis-label">
                {formatCount(maxInstalls * fraction)}
              </text>
            </g>
          );
        })}
        <text
          x={width - margin.right + 6}
          y={margin.top + 4}
          textAnchor="start"
          className="svg-axis-label"
        >
          {formatPercent(maxShare)}
        </text>
        <text
          x={width - margin.right + 6}
          y={baseline + 4}
          textAnchor="start"
          className="svg-axis-label"
        >
          0%
        </text>
        {barGeometry.map((bar, idx) => (
          <rect
            key={points[idx].date}
            x={bar.x}
            y={bar.y}
            width={bar.width}
            height={bar.height}
            rx={Math.min(3, bar.width / 2)}
            className="svg-bar"
          >
            <title>
              {points[idx].date}：{formatCount(points[idx].installs)} 台 · 占比{' '}
              {formatPercent(points[idx].share)}
            </title>
          </rect>
        ))}
        <polyline points={polyline} className="svg-line" />
        {linePoints.map((point, idx) => (
          <circle
            key={`dot-${points[idx].date}`}
            cx={point.x}
            cy={point.y}
            r={2.6}
            className="svg-dot"
          >
            <title>
              {points[idx].date} 占比 {formatPercent(points[idx].share)}
            </title>
          </circle>
        ))}
        {markers.map((marker) => {
          const point = points[marker.index];
          const x = margin.left + marker.index * step + step / 2;
          return (
            <g key={marker.label}>
              <line
                x1={x}
                x2={x}
                y1={margin.top}
                y2={baseline}
                className="svg-marker-line"
              />
              <text x={x} y={height - 12} textAnchor="middle" className="svg-marker-label">
                {marker.label}
              </text>
              <title>
                {marker.label}（{point.date}）：{formatCount(point.installs)} 台 ·{' '}
                {formatPercent(point.share)}
              </title>
            </g>
          );
        })}
        {points.map((point, idx) => {
          if (offsetMarkerLabel(pointOffsets[idx] ?? null) !== null) return null;
          const only = points.length <= 1 || idx === 0 || idx === points.length - 1;
          if (!only) return null;
          const x = margin.left + idx * step + step / 2;
          return (
            <text
              key={`x-${point.date}`}
              x={x}
              y={height - 12}
              textAnchor="middle"
              className="svg-axis-label"
            >
              {point.date.slice(5)}
            </text>
          );
        })}
      </svg>
      <details className="chart-table">
        <summary>查看采用数据表</summary>
        <div className="table-scroll chart-table-scroll">
          <table>
            <caption className="visually-hidden">
              {versionText} 发布后每日采用（相对发布日 D0）
            </caption>
            <thead>
              <tr>
                <th scope="col">相对日</th>
                <th scope="col">日期</th>
                <th scope="col">活跃设备数</th>
                <th scope="col">平台占比</th>
              </tr>
            </thead>
            <tbody>
              {points.map((point, idx) => {
                const offset = pointOffsets[idx];
                return (
                  <tr key={point.date}>
                    <th scope="row">
                      {adoptionRelativeDayLabel(offset === null ? idx : offset)}
                    </th>
                    <td>{point.date}</td>
                    <td>{formatCount(point.installs)}</td>
                    <td>{formatPercent(point.share)}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </details>
    </div>
  );
}
