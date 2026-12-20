import {model, viewer, familyOf, membersOf, kidsOf, gradeName, familyShortName, thumbOf} from './state.js';
import {familyPhoto} from './people.js';
import {firstName} from '/directory.js';

export function myFamily() {
  return familyOf(viewer());
}

export function familyEntries() {
  return model.families
    .filter(f => kidsOf(f).length)
    .map(f => ({
      family: f,
      name: familyShortName(f),
      grades: [...new Set(kidsOf(f).map(gradeName).filter(Boolean))],
      members: membersOf(f).map(p => firstName(p.name_show)).filter(Boolean),
      photoUrl: thumbOf(familyPhoto(f)),
      href: f.path,
    }));
}

export function familySearchText(family) {
  return `${family.name || ''} ${membersOf(family).map(p => p.name_show).join(' ')}`.toLowerCase();
}
