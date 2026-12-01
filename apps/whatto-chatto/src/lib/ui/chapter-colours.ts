/** The colours of a chapter: its badge and its large numeral. */
export interface ChapterColours {
  badge: string;
  numeral: string;
  text: string;
}

const COLOURS: ChapterColours[] = [
  { badge: 'bg-accent text-bg', numeral: 'text-accent/15', text: 'text-accent' },
  { badge: 'bg-pink text-white', numeral: 'text-pink/15', text: 'text-pink' },
  { badge: 'bg-lime text-on-lime', numeral: 'text-ink/10', text: 'text-ink' },
  { badge: 'bg-ink text-bg', numeral: 'text-ink/10', text: 'text-ink' }
];

/** Returns the colours of the chapter with this number. Chapters take the colours in turn. */
export const chapterColours = (number: number): ChapterColours =>
  COLOURS[(number - 1) % COLOURS.length];
