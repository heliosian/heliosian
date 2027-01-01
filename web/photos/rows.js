export function layRows(shapes, width, target, gap) {
  const n = shapes.length;
  const best = new Array(n + 1).fill(Infinity);
  const from = new Array(n + 1).fill(0);
  best[0] = 0;
  for (let start = 0; start < n; start++) {
    let ratios = 0;
    for (let end = start + 1; end <= n; end++) {
      ratios += shapes[end - 1].width / shapes[end - 1].height;
      const height = (width - gap * (end - start - 1)) / ratios;
      const last = end === n && height > target;
      const cost = best[start] + (last ? 0 : (height / target - 1) ** 2);
      if (cost < best[end]) {
        best[end] = cost;
        from[end] = start;
      }
      if (height < target / 2) {
        break;
      }
    }
  }
  const rows = [];
  for (let end = n; end > 0; end = from[end]) {
    rows.unshift([from[end], end]);
  }
  const boxes = [];
  let top = 0;
  for (const [start, end] of rows) {
    const row = shapes.slice(start, end);
    const ratios = row.reduce((sum, s) => sum + s.width / s.height, 0);
    const full = (width - gap * (row.length - 1)) / ratios;
    const height = end === n ? Math.min(full, target * 1.3) : full;
    let left = 0;
    for (const s of row) {
      const w = height * s.width / s.height;
      boxes.push({left, top, width: w, height});
      left += w + gap;
    }
    top += height + gap;
  }
  return {boxes, height: Math.max(0, top - gap)};
}
