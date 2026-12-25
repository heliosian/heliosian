import {openImageCrop, openPhotoLightbox} from '/crop.js';
import {el, svg, imageWide, copyText, report} from '/elements.js';
import {dropMenu} from '/dropdown.js';

function heroButton(icon, label, onClick) {
  const node = el('button', 'hero-action');
  node.type = 'button';
  node.title = label;
  node.setAttribute('aria-label', label);
  node.append(svg(icon));
  node.addEventListener('click', onClick);
  return node;
}

export function detailHero({imageUrl, title, path, className, stamp, extras = [], edit}) {
  const wrap = el('div', 'detail-hero');
  const picture = imageWide(imageUrl, title, 'detail-hero-image ' + (className || ''));
  const actions = el('div', 'hero-actions');
  actions.append(heroButton('share', 'Share this page', async () => {
    const url = location.origin + path;
    if (navigator.share) {
      try {
        await navigator.share({title, url});
        return;
      } catch {
      }
    }
    copyText(url, 'Link copied');
  }));
  if (imageUrl) {
    picture.classList.add('is-openable');
    picture.addEventListener('click', () => openPhotoLightbox(imageUrl));
  }
  wrap.append(picture, actions);
  if (stamp) {
    wrap.append(stamp);
  }
  wrap.append(...extras);
  if (edit) {
    wrap.append(heroImageBar({image: edit.image, imageUrl, query: title, tools: edit.tools, save: edit.save}));
  }
  return wrap;
}

export function heroImageBar({image, imageUrl, query, tools, save}) {
  const bar = el('div', 'hero-image-bar');
  const put = async picked => {
    const controls = [...bar.childNodes];
    bar.replaceChildren(el('span', 'hero-image-status', 'Uploading…'));
    if (!await report(async () => save((await tools.uploadImage(picked)).name))) {
      bar.replaceChildren(...controls);
    }
  };
  const file = el('input');
  file.type = 'file';
  file.accept = 'image/*';
  file.hidden = true;
  file.addEventListener('change', () => {
    if (file.files.length) {
      put(file.files[0]);
    }
  });
  const toggle = el('button', 'hero-image-action');
  toggle.type = 'button';
  toggle.append(svg('image'), el('span', '', 'Edit image'), svg('chevron-down'));
  const items = [
    {icon: 'up', words: 'Upload image', run: () => file.click()},
    {icon: 'search', words: 'Find an image', run: () => tools.openImageSearch(query, picked => report(() => save(picked.name)))},
  ];
  if (image) {
    items.push({icon: 'crop', words: 'Crop', run: () => openImageCrop(imageUrl, put)}, {icon: 'trash', words: 'Remove', run: () => save('')});
  }
  const holder = dropMenu(toggle, items);
  holder.append(file);
  bar.append(holder);
  return bar;
}
