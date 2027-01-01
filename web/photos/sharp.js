import {pictureUrl} from './state.js';

const mediumSide = 1280;

export function pixelsOf({width, height}) {
  return Math.max(width, height) * Math.min(devicePixelRatio, 2);
}

export function sharpen(a, photo, pixels, show) {
  let img = null;
  let stopped = false;
  const read = async () => {
    for (const size of pixels > mediumSide * 1.1 ? ['medium', 'large'] : ['medium']) {
      img = new Image();
      img.alt = '';
      img.src = pictureUrl(a, photo, size);
      try {
        await img.decode();
      } catch {
        return false;
      }
      if (stopped) {
        return false;
      }
      show(img);
    }
    img = null;
    return true;
  };
  return {
    done: read(),
    stop: () => {
      stopped = true;
      if (img && !img.isConnected) {
        img.removeAttribute('src');
      }
    },
  };
}
