const screensKept = 3;

export function sheet(node, make) {
  const up = new Map();
  let boxes = [];

  function lowest(test) {
    let low = 0;
    let high = boxes.length;
    while (low < high) {
      const half = (low + high) >> 1;
      if (test(boxes[half])) {
        high = half;
      } else {
        low = half + 1;
      }
    }
    return low;
  }

  function place(item, {left, top, width, height}) {
    Object.assign(item.style, {left: left + 'px', top: top + 'px', width: width + 'px', height: height + 'px'});
  }

  function from() {
    return node.getBoundingClientRect().top;
  }

  function below(y) {
    const at = y - from();
    return Math.min(boxes.length - 1, lowest(b => b.top + b.height > at));
  }

  return {
    lay: laid => {
      boxes = laid.boxes;
      node.style.height = laid.height + 'px';
      for (const [n, item] of up) {
        place(item, boxes[n]);
      }
    },
    show: (top, bottom) => {
      const at = from();
      const ahead = screensKept * (bottom - top);
      const first = lowest(b => b.top + b.height > top - at - ahead);
      const end = lowest(b => b.top >= bottom - at + ahead);
      for (const [n, item] of up) {
        if ((n < first || n >= end) && !item.contains(document.activeElement)) {
          item.remove();
          up.delete(n);
        }
      }
      let next = null;
      for (let n = end - 1; n >= first; n--) {
        let item = up.get(n);
        if (!item) {
          item = make(n);
          place(item, boxes[n]);
          up.set(n, item);
          node.insertBefore(item, next);
        }
        next = item;
      }
    },
    item: n => up.get(n),
    size: n => boxes[n],
    below,
    seen: (top, bottom) => [below(top), below(bottom)],
    at: n => {
      const top = from() + boxes[n].top;
      return {top, bottom: top + boxes[n].height};
    },
  };
}
