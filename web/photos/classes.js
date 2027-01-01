export const schools = [
  {key: 'lower', name: 'Lower School', grades: ['K', '1', '2', '3', '4'], said: /\bLower School\b|\bLS\b/, classes: [
    {key: 'hummingbirds', name: 'Hummingbirds', grades: 'K'},
    {key: 'falcons', name: 'Falcons', grades: '1/2'},
    {key: 'hawks', name: 'Hawks', grades: '1/2'},
    {key: 'jays', name: 'Jays', grades: '3/4'},
    {key: 'ravens', name: 'Ravens', grades: '3/4'},
  ]},
  {key: 'middle', name: 'Middle School', grades: ['5', '6', '7', '8'], said: /\bMiddle School\b|\bMS\b/, classes: [
    {key: 'condors', name: 'Condors', grades: '5/6'},
    {key: 'ospreys', name: 'Ospreys', grades: '5/6'},
    {key: 'herons', name: 'Herons', grades: '7/8'},
    {key: 'egrets', name: 'Egrets', grades: '7/8'},
  ]},
];

const all = schools.flatMap(s => [s, ...s.classes]);

export function classOf(key) {
  return all.find(c => c.key === key) || null;
}

function gradesIn(name) {
  const order = 'K12345678';
  const range = name.match(/(?<![\w/-])(K|[1-8])\s*[-–]\s*([1-8])(?![\w/-])/);
  if (range) {
    return [...order.slice(order.indexOf(range[1]), order.indexOf(range[2]) + 1)];
  }
  const one = name.match(/\b([1-8])(?:st|nd|rd|th) Grade\b/i);
  return one ? [one[1]] : [];
}

export function classesIn(name) {
  const grades = gradesIn(name);
  const found = [];
  for (const s of schools) {
    const named = s.classes.filter(c => new RegExp(`\\b${c.name}?\\b`, 'i').test(name) || (/\bCospreys?\b/i.test(name) && ['condors', 'ospreys'].includes(c.key)));
    if (named.length || s.said.test(name) || s.grades.some(g => grades.includes(g))) {
      found.push(s.key, ...named.map(c => c.key));
    }
  }
  return found;
}
