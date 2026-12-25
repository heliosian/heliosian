import {el, svg, button, toast} from '/elements.js';
import {openPhotoLightbox} from '/crop.js';
import {sideCard} from '/sidecard.js';

async function keep(edit, file) {
  try {
    await edit.save(file ? (await edit.uploadImage(file)).name : '');
  } catch (err) {
    toast(err.message);
  }
}

export function flyerPicker(className, icon, words, edit) {
  const file = el('input');
  file.type = 'file';
  file.accept = 'image/*';
  file.hidden = true;
  file.addEventListener('change', () => {
    if (file.files.length) {
      keep(edit, file.files[0]);
    }
  });
  const label = el('label', className);
  label.append(svg(icon), el('span', '', words), file);
  return label;
}

export function flyerCard({title, url, none, edit, newTab}) {
  if (!url && !edit) {
    return null;
  }
  const card = sideCard('flyer-card');
  card.append(el('div', 'side-title flyer-head', 'Flyer'));
  if (url) {
    const open = el(newTab ? 'a' : 'button', 'flyer-open');
    if (newTab) {
      open.href = url;
      open.target = '_blank';
      open.rel = 'noopener';
    } else {
      open.type = 'button';
      open.addEventListener('click', () => openPhotoLightbox(url));
    }
    open.title = 'View full size';
    const img = el('img', 'flyer-image');
    img.src = url;
    img.alt = `${title} flyer`;
    open.append(img);
    card.append(open);
  } else {
    card.append(el('div', 'side-line', none));
  }
  if (edit) {
    const bar = el('div', 'flyer-actions');
    bar.append(flyerPicker('button button-secondary button-small', 'up', url ? 'Replace' : 'Upload', edit));
    if (url) {
      bar.append(button('Remove', 'trash', 'button button-secondary button-small', () => keep(edit)));
    }
    card.append(bar);
  }
  return card;
}
