import {button} from '/elements.js';

export const answerLabels = {yes: 'Yes', maybe: 'Maybe', no: 'No'};

export function isAnswer(word) {
  return Object.hasOwn(answerLabels, word);
}

export function answerChoices(words, maybe) {
  return Object.keys(answerLabels).filter(word => word !== 'maybe' || maybe).map(word => [word, words[word]]);
}

export function answerIcon(word) {
  return word === 'yes' ? 'check' : word === 'no' ? 'close' : word === 'maybe' ? 'clock' : 'info';
}

export function ownAnswers(event, className, say) {
  return answerChoices(answerLabels, event.maybe).map(([word, label]) => button(label, answerIcon(word), className(word, event.answer === word), () => say(event.answer === word ? '' : word)));
}
