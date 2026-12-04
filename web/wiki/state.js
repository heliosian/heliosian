import {api} from '/api.js';
import {me as whoAmI} from '/data.js';
import {pickedPattern, postPhoto} from '/images.js';

export const state = {pages: [], sides: new Map(), moved: new Map(), user: null, viewer: '', admin: false};

export function sidesOf(p) {
  return state.sides.get(p.id) || [];
}

const bodies = new Map();

export async function loadModel() {
  const [viewer, {results, resources}] = await Promise.all([
    whoAmI(),
    api('QUERY', '/api/q', {queries: {
      pages: '(from DOCUMENT (where (= kind "wiki") (blank superseded_by)) (order name asc) (columns name content parent order author slug path hidden))',
      person: '(from PERSON (where (= id @viewer)) (columns name_show))',
      photo: '(from PHOTO (where (= person @viewer) ready) (order order asc) (limit 1))',
      admin: '(from PERSON (where (= id @viewer) (admin_of "wiki")))',
      cards: '(from DOCUMENT (where (= relation "side") (blank parent.superseded_by)) (order order asc) (columns name content parent))',
      redirects: '(from REDIRECT (where (= app "wiki")) (columns old new))',
    }}),
  ]);
  state.moved = new Map((results.redirects || []).map(id => {
    const row = resources.REDIRECT[id];
    return [row.old.toLowerCase(), row.new];
  }));
  state.sides = new Map();
  for (const id of results.cards || []) {
    const row = resources.DOCUMENT[id];
    const list = state.sides.get(row.parent) || [];
    list.push({id, name: row.name, content: row.content || ''});
    state.sides.set(row.parent, list);
  }
  state.admin = (results.admin || []).length > 0;
  state.pages = (results.pages || []).map(id => {
    const row = resources.DOCUMENT[id];
    return {id, name: row.name, content: row.content, parent: row.parent || '', order: row.order || '', author: row.author || '', slug: row.slug || '', path: row.path, hidden: row.hidden === 'Yes'};
  });
  state.viewer = (results.person || [])[0] || '';
  const self = state.viewer ? resources.PERSON[state.viewer] : null;
  const name = self ? self.name_show : viewer.email;
  state.user = {
    email: viewer.email,
    name,
    initial: name[0].toUpperCase(),
    photoUrl: (results.photo || []).length ? `/api/blob/${results.photo[0]}/thumbnail` : '',
  };
}

export function me() {
  return state.user;
}

export function page(id) {
  return state.pages.find(p => p.id === id) || null;
}

export function segmentOf(p) {
  return p.slug || p.name.replace(/[^\p{L}\p{N}]+/gu, '-').replace(/^-|-$/g, '') || p.id;
}

function childAt(parent, segment) {
  const wanted = segment.toLowerCase();
  return state.pages.filter(p => p.parent === parent).sort(bySiblingOrder).find(p => segmentOf(p).toLowerCase() === wanted) || null;
}

function movedTo(path) {
  const moved = state.moved.get(path.toLowerCase());
  return moved ? page(moved.slice('/p/'.length)) : null;
}

export function pageAt(segments) {
  if (segments.length === 1 && page(segments[0])) {
    return page(segments[0]);
  }
  let at = null;
  for (let i = 0; i < segments.length; i++) {
    const live = at ? decodeURIComponent(pagePath(at)) : '/p';
    at = childAt(at ? at.id : '', segments[i]) || movedTo(`/p/${segments.slice(0, i + 1).join('/')}`) || movedTo(`${live}/${segments[i]}`);
    if (!at) {
      return null;
    }
  }
  return at;
}

export function pagePath(p) {
  return p.path;
}

export function editPath(p) {
  return `${pagePath(p)}/edit`;
}

export function historyPath(p, version) {
  return `${pagePath(p)}/history${version ? `/${version.id}` : ''}`;
}

const versionID = /^doc[0-9A-Za-z]{11}$/;

export function routeOf(segments) {
  const whole = pageAt(segments);
  if (whole) {
    return {p: whole, view: 'page'};
  }
  const last = segments.at(-1);
  if (last === 'edit' || last === 'history') {
    const p = pageAt(segments.slice(0, -1));
    return p ? {p, view: last} : null;
  }
  if (segments.at(-2) === 'history' && versionID.test(last)) {
    const p = pageAt(segments.slice(0, -2));
    return p ? {p, view: 'version', version: last} : null;
  }
  return null;
}

export async function versionsOf(p) {
  const id = JSON.stringify(p.id);
  const {results, resources} = await api('QUERY', '/api/q', {queries: {
    versions: `(from DOCUMENT (where (= superseded_by ${id}) (= kind "wiki")) (order order asc) (columns name content url author published))`,
    cards: `(from DOCUMENT (where (= relation "side") (= parent.superseded_by ${id})) (order order asc) (columns name content parent))`,
    people: `(from PERSON (where (in id (select DOCUMENT.author (= superseded_by ${id})))) (columns name_show))`,
  }});
  const cards = new Map();
  for (const card of results.cards || []) {
    const row = resources.DOCUMENT[card];
    const list = cards.get(row.parent) || [];
    list.push({id: card, name: row.name || '', content: row.content || ''});
    cards.set(row.parent, list);
  }
  return (results.versions || []).map((v, i) => {
    const row = resources.DOCUMENT[v];
    const person = row.author && resources.PERSON ? resources.PERSON[row.author] : null;
    return {
      id: v,
      number: i + 1,
      name: row.name || '',
      content: row.content || '',
      address: row.url ? new URL(row.url).pathname : '',
      author: row.author || '',
      by: person ? person.name_show : '',
      at: row.published || '',
      sides: cards.get(v) || [],
    };
  });
}

export function restore(p, version, texts) {
  const [text, ...sides] = texts;
  return save(p.id, p.parent, p.slug, version.name, text, version.sides.map((card, i) => ({name: card.name, body: sides[i]})));
}

function bySiblingOrder(a, b) {
  if (a.order !== b.order) {
    if (!a.order || !b.order) {
      return a.order ? -1 : 1;
    }
    return a.order < b.order ? -1 : 1;
  }
  return a.name.localeCompare(b.name);
}

export function mine(p) {
  return Boolean(state.viewer) && p.author === state.viewer;
}

export function listed(p) {
  return !p.hidden || mine(p) || state.admin;
}

export function childrenOf(id) {
  return state.pages.filter(p => p.parent === id && listed(p)).sort(bySiblingOrder);
}

export function pageCount(id) {
  return childrenOf(id).reduce((n, c) => n + 1 + pageCount(c.id), 0);
}

export function hasChildren(p) {
  return state.pages.some(c => c.parent === p.id);
}

export function trail(p) {
  const out = [];
  for (let at = page(p.parent); at; at = page(at.parent)) {
    out.unshift(at);
  }
  return out;
}

export function under(p, ancestor) {
  return trail(p).some(a => a.id === ancestor.id);
}

export function setHidden(id, hidden) {
  return api('POST', '/api/q', {batch: [{set: id, cells: {hidden}}]});
}

export function setOrder(id, key) {
  return api('POST', '/api/q', {batch: [{set: id, cells: {order: key}}]});
}

export function body(p) {
  if (!p.content) {
    return Promise.resolve('');
  }
  if (!bodies.has(p.content)) {
    const text = fetch(`/api/blob/${p.content}/blob`).then(res => {
      if (!res.ok) {
        throw new Error(`Couldn’t read the page (${res.status}).`);
      }
      return res.text();
    });
    bodies.set(p.content, text);
    text.catch(() => bodies.delete(p.content));
  }
  return bodies.get(p.content);
}

const picturePath = /^\/api\/blob\/pho[0-9A-Za-z]{11}\/image$/;

export function splitHeader(md) {
  const front = md.match(/^---\n([\s\S]*?)\n---\n/);
  if (!front) {
    return {header: '', text: md};
  }
  const line = front[1].split('\n').find(l => l.startsWith('header_image:'));
  const value = line ? line.slice('header_image:'.length).trim() : '';
  return {header: picturePath.test(value) ? value : '', text: md.slice(front[0].length)};
}

export async function placePictures(id, markdown) {
  const placed = new Map();
  for (const name of new Set(markdown.match(pickedPattern) || [])) {
    const made = await postPhoto({document: id}, name);
    placed.set(name, `/api/blob/${made.result[0]}/image`);
  }
  return markdown.replace(pickedPattern, name => placed.get(name));
}

const backgrounds = ['backpacking', 'building', 'camping', 'library', 'math', 'music', 'nature', 'science', 'writing'];

export function defaultHeader(p) {
  const top = trail(p)[0] || p;
  let sum = 0;
  for (const c of top.id) {
    sum = (sum * 31 + c.charCodeAt(0)) >>> 0;
  }
  return `/backgrounds/${backgrounds[sum % backgrounds.length]}.jpg`;
}

export async function headerFor(p) {
  const chain = [p, ...trail(p).reverse()];
  const texts = await Promise.all(chain.map(body));
  for (const md of texts) {
    const {header} = splitHeader(md);
    if (header) {
      return header;
    }
  }
  return defaultHeader(p);
}

export function firstSentence(md) {
  let fenced = false;
  for (const line of splitHeader(md).text.split('\n')) {
    if (line.startsWith('```')) {
      fenced = !fenced;
      continue;
    }
    if (fenced || /^\s*#{1,6}\s/.test(line)) {
      continue;
    }
    const text = line
      .replace(/!\[[^\]]*\]\([^)]*\)/g, '')
      .replace(/^\s*(#{1,6}\s|>\s?|[-*]\s+|\d+[.)]\s+)/, '')
      .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
      .replace(/\*\*|\*|`/g, '')
      .trim();
    if (!text) {
      continue;
    }
    const end = text.search(/[.!?](\s|$)/);
    return end < 0 ? text : text.slice(0, end + 1);
  }
  return '';
}

export function joinHeader(header, text) {
  if (!header) {
    return text;
  }
  return `---\nheader_image: ${header}\n---\n${text}`;
}

export async function setHeader(id, header) {
  await loadModel();
  const p = page(id);
  const {text} = splitHeader(await body(p));
  return save(p.id, p.parent, p.slug, p.name, joinHeader(header, text));
}

export function save(document, parent, slug, name, text, sides) {
  return api('POST', '/api/do/wiki', {document, parent, slug, name, body: text, sides});
}

export function remove(p) {
  return api('POST', '/api/q', {batch: [...sidesOf(p).map(card => ({delete: card.id})), {delete: p.id}]});
}
