import {api} from '/api.js';
import {me as whoAmI} from '/data.js';
import {write} from '/batch.js';
import {postPhoto} from '/images.js';
import {parseDate, schoolYear} from '/days.js';
import {classesIn} from './classes.js';

export const state = {albums: [], categories: [], user: null, admin: false, everyone: '', staff: ''};

const googleSides = [256, 400, 600, 1000];
const thumbnailEnough = 480;
const vidigamiHost = 'app.vidigami.com';
const googleHosts = ['photos.app.goo.gl', 'photos.google.com'];

export async function loadModel() {
  const [viewer, {results, resources}, vidigami] = await Promise.all([
    whoAmI(),
    api('QUERY', '/api/q', {queries: {
      categories: '(from GROUP (where (= kind "album") (blank url)) (order order asc) (columns name))',
      albums: '(from GROUP (where (= kind "album") (not (blank url)) (!= status "closed")) (columns name url start timing parent path visible_to added_by))',
      covers: '(from PHOTO (where (= group.kind "album") ready) (order order asc) (columns group image))',
      person: '(from PERSON (where (= id @viewer)) (columns name_show))',
      photo: '(from PHOTO (where (= person @viewer) ready) (order order asc) (limit 1))',
      admin: '(from PERSON (where (= id @viewer) (admin_of "photos")))',
      audiences: '(from GROUP (where (= kind "group") (in slug "everyone" "staff")) (columns slug))',
    }}),
    api('GET', '/api/vidigami-albums'),
  ]);
  const covers = new Map(results.covers.map(id => [resources.PHOTO[id].group, id]).reverse());
  state.categories = results.categories.map(id => ({id, name: resources.GROUP[id].name, key: keyOf(resources.GROUP[id].name)}));
  state.albums = results.albums.map(id => {
    const row = resources.GROUP[id];
    const start = row.start ? row.start.slice(0, 10) : '';
    return {
      id, name: row.name, url: row.url, start, category: row.parent, path: row.path, audience: row.visible_to || '',
      year: row.timing || (start ? schoolYear(start) : ''), cover: covers.get(id) || '', mine: row.added_by === results.person[0],
    };
  });
  state.albums.push(...vidigami.map(v => {
    const category = state.categories.find(c => c.name === v.category);
    return {
      id: v.id, name: v.name, url: v.url, start: v.start, category: category ? category.id : '', path: `/vidigami/${encodeURIComponent(v.id)}`, audience: '',
      year: v.year || (v.start ? schoolYear(v.start) : ''), cover: '', coverAt: v.cover ? `/api/vidigami-cover/${encodeURIComponent(v.id)}` : '', mine: false, fromVidigami: true,
    };
  }));
  for (const a of state.albums) {
    a.classes = classesIn(a.name);
  }
  for (const id of results.audiences) {
    state[resources.GROUP[id].slug] = id;
  }
  state.admin = results.admin.length > 0;
  const self = resources.PERSON[results.person[0]];
  state.user = {
    id: results.person[0],
    email: viewer.email,
    name: self.name_show,
    initial: self.name_show[0].toUpperCase(),
    photoUrl: results.photo.length ? `/api/blob/${results.photo[0]}/thumbnail` : '',
  };
}

function keyOf(name) {
  return name.toLowerCase().replace(/[^a-z0-9]+/g, '-');
}

export function me() {
  return state.user;
}

export function album(id) {
  return state.albums.find(a => a.id === id) || null;
}

export function keeps(a) {
  return !a.fromVidigami && (state.admin || a.mine);
}

export function onVidigami(a) {
  return new URL(a.url).hostname === vidigamiHost;
}

export function onGoogle(url) {
  return URL.canParse(url) && googleHosts.includes(new URL(url).hostname);
}

export function isShared(url) {
  return onGoogle(url) && (new URL(url).hostname === googleHosts[0] || new URL(url).pathname.startsWith('/share/'));
}

export function yearKey(year) {
  return year.slice(0, 4);
}

export function years() {
  return [...new Set(state.albums.map(a => a.year).filter(Boolean))].sort().reverse();
}

const dayFormat = new Intl.DateTimeFormat('en-US', {month: 'short', day: 'numeric', year: 'numeric'});

export function dateOf(a) {
  return a.start ? dayFormat.format(parseDate(a.start)) : a.year;
}

export function sayDay(day) {
  return dayFormat.format(parseDate(day));
}

export function opensOn(a) {
  if (onVidigami(a)) {
    return 'Vidigami, which asks you to sign in';
  }
  return onGoogle(a.url) ? 'Google Photos' : new URL(a.url).hostname;
}

export function coverUrl(a, pixels) {
  if (a.cover) {
    return `/api/blob/${a.cover}/${pixels > thumbnailEnough ? 'image' : 'thumbnail'}`;
  }
  if (a.fromVidigami) {
    return a.coverAt;
  }
  return isShared(a.url) ? `/api/album-cover/${a.id}/${googleSides.find(side => pixels <= side * 1.15) || googleSides.at(-1)}` : '';
}

const photosRead = new Map();
const photosKept = 10 * 60 * 1000;

export function photosOf(a) {
  const held = photosRead.get(a.id);
  if (held && Date.now() - held.at < photosKept) {
    return held.photos;
  }
  const photos = api('GET', `/api/vidigami-photos/${encodeURIComponent(a.id)}`);
  photosRead.set(a.id, {photos, at: Date.now()});
  photos.catch(() => photosRead.delete(a.id));
  return photos;
}

let feedRead = null;

export function feedHeld() {
  return feedRead && feedRead.albums === state.albums && Date.now() - feedRead.at < photosKept ? feedRead.items : null;
}

export async function readFeed() {
  const albums = state.albums;
  const [posts, days] = await Promise.all([api('GET', '/api/vidigami-posts'), api('GET', '/api/album-days')]);
  const byId = new Map(albums.map(a => [a.id, a]));
  const items = [
    ...posts.filter(post => byId.has(post.album)).map(post => ({post, a: byId.get(post.album), day: post.day, sort: post.day})),
    ...albums.filter(a => !a.fromVidigami).map(a => {
      const day = a.start || days[a.id] || '';
      return {a, day, sort: day || (a.year ? `${yearKey(a.year)}-08-01` : '')};
    }),
  ].sort((one, two) => two.sort.localeCompare(one.sort));
  feedRead = {albums, items, at: Date.now()};
  return items;
}

export function photoPath(a, photo) {
  return `${a.path}/${encodeURIComponent(photo.id)}`;
}

export function pictureUrl(a, photo, size) {
  return `/api/vidigami-photo/${encodeURIComponent(a.id)}/${encodeURIComponent(photo.id)}/${size}`;
}

export function videoUrl(a, photo) {
  return `/api/vidigami-video/${encodeURIComponent(a.id)}/${encodeURIComponent(photo.id)}`;
}

export function countOf(photos) {
  const videos = photos.filter(p => p.kind === 'video').length;
  const said = (count, word) => (count ? [`${count.toLocaleString('en-US')} ${word}${count === 1 ? '' : 's'}`] : []);
  return [...said(photos.length - videos, 'photo'), ...said(videos, 'video')].join(', ');
}

export async function saveAlbum(a, cells, cover) {
  let id = a ? a.id : '';
  if (a) {
    await write([{set: id, cells}]);
  } else {
    id = (await write([{insert: 'GROUP', as: 'album', row: {...cells, kind: 'album', status: 'open', posting: 'none', replying: 'none', added_by: state.user.id}}])).album;
  }
  const old = a ? a.cover : '';
  if (cover === old) {
    return;
  }
  if (cover) {
    await postPhoto({group: id}, cover);
  }
  if (old) {
    await write([{delete: old}]);
  }
}

export function removeAlbum(a) {
  return write([...(a.cover ? [{delete: a.cover}] : []), {delete: a.id}]);
}
