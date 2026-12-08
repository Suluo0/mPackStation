export const ITEM_TILE_HEIGHT = 60;
export const ITEM_GRID_GAP = 6;
export const ITEM_MIN_WIDTH = 68;
const OVERSCAN_ROWS = 3;

/** Keep mounted rows proportional to the viewport, including at the last partial row. */
export function itemGridWindow(count: number, width: number, height: number, scrollTop: number) {
  const columns = Math.max(1, Math.floor((width + ITEM_GRID_GAP) / (ITEM_MIN_WIDTH + ITEM_GRID_GAP)));
  const stride = ITEM_TILE_HEIGHT + ITEM_GRID_GAP;
  const rows = Math.ceil(count / columns);
  const first = Math.min(Math.max(0, rows - 1), Math.max(0, Math.floor(scrollTop / stride)));
  const startRow = Math.max(0, first - OVERSCAN_ROWS);
  const endRow = Math.min(rows, Math.ceil((Math.max(0, scrollTop) + height) / stride) + OVERSCAN_ROWS);
  return {
    columns, stride, start: startRow * columns, end: Math.min(count, endRow * columns),
    offset: startRow * stride, totalHeight: Math.max(0, rows * stride - ITEM_GRID_GAP),
  };
}
