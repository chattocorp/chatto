// The text of the design-system tour. Each section explains one part of the
// design system of the Chatto web app and shows a live demo of it. The rules
// come from `apps/frontend/DESIGN_SYSTEM.md`, which is the authority.

/** A section of the tour. */
export interface DesignSection {
  id: string;
  /** The name of the live demo, see `demos/index.ts`. */
  demo: string;
  icon: string;
  title: string;
  /** Plain text. A word between backticks is shown as code. */
  lede: string;
  /** The rules of this part, each one or two short sentences. */
  rules: string[];
  /** The source files of this part, as paths from the repository root. */
  sources: string[];
}

export const DESIGN_SECTIONS: DesignSection[] = [
  {
    id: 'surfaces',
    demo: 'surfaces',
    icon: 'icon-[lucide--layers-2]',
    title: 'Four surface levels',
    lede: 'Chatto separates the areas of a screen with fills. Four surface colours give four levels.',
    rules: [
      'A nested element goes up one level at most. `background` contains `surface`, `surface` contains `surface-emphasized`, and `surface-emphasized` contains `surface-strong`.',
      'If one level does not separate two areas sufficiently, add a border or change the composition. Do not skip a level.',
      'The light theme and the dark theme are not mirror images. In the light theme, `surface` is a tinted grey for the parts that stay on the screen. In the dark theme, each level is lighter than the level below it.',
      'In the light theme, white is for form fields.'
    ],
    sources: ['apps/frontend/src/styles/themes.css', 'apps/frontend/src/styles/tokens.css']
  },
  {
    id: 'colour',
    demo: 'colours',
    icon: 'icon-[lucide--palette]',
    title: 'A colour has a meaning',
    lede: 'A colour token names an intent, not a look. Feature code uses `action` or `danger`, and never a palette colour such as blue.',
    rules: [
      '`action` is the accent that the user selects. Nine accents exist, and cyan is the default. Change the accent above.',
      'The warning, danger, presence, and server identity colours do not change with the accent.',
      'The accent is never the only sign of a status.',
      'A `Pill` is the label for a status or a scope. It replaces each one-off coloured badge.'
    ],
    sources: ['apps/frontend/src/lib/ui/Pill.svelte', 'apps/frontend/src/styles/themes.css']
  },
  {
    id: 'depth',
    demo: 'depth',
    icon: 'icon-[lucide--box]',
    title: 'Depth is a setting',
    lede: 'Raised controls have a faint highlight at the top and a soft rim. Empty indicators look recessed. The user decides how much.',
    rules: [
      'The Depth setting goes from 0 to 100. At 0 the app is flat, 50 is the default, and 100 is very 3D. Move the slider above.',
      'Feature code does not add its own gradient or shadow. It uses the shared depth utilities, such as `control-raised` and `surface-lowered`.',
      'Buttons have no cast shadow. A pressed button changes its fill. A ghost button stays flat, and a disabled control has no depth.'
    ],
    sources: ['apps/frontend/src/styles/controls.css', 'apps/frontend/src/styles/themes.css']
  },
  {
    id: 'actions',
    demo: 'actions',
    icon: 'icon-[lucide--mouse-pointer-click]',
    title: 'One recommended action',
    lede: '`Button` has one variant for each meaning. The default variant, `action`, marks the recommended action.',
    rules: [
      '`neutral` gives emphasis without competition with the recommended action. `secondary` is for Cancel and for quiet alternatives. `ghost` is for commands of low emphasis.',
      '`warning` and `danger` are for actions that have that meaning themselves.',
      '`danger-secondary` stays quiet until hover or focus. `danger-ghost` is a state that becomes a destructive action, such as Joined, which changes to Leave.',
      'Each settings panel has one recommended action.',
      'A button with a label has large round corners at each size.'
    ],
    sources: ['apps/frontend/src/lib/ui/form/Button.svelte', 'apps/frontend/src/styles/actions.css']
  },
  {
    id: 'forms',
    demo: 'forms',
    icon: 'icon-[lucide--text-cursor-input]',
    title: 'Fields that agree',
    lede: 'Each type of field has one component. The label, the description, and the error are in the same position in each of them.',
    rules: [
      'A field with focus shows the action colour on its border. An invalid field shows the error colour in the same way. Type a capital letter in the room address.',
      '`Checkbox` is for an independent setting that is on or off. `ChoiceRow` is for one choice from a short list that stays visible.',
      '`Select` is for a compact choice from a long list. `SegmentedControl` is for a compact choice of one mode.'
    ],
    sources: [
      'apps/frontend/src/lib/ui/form/TextInput.svelte',
      'apps/frontend/src/lib/ui/form/Select.svelte',
      'apps/frontend/src/lib/ui/form/Checkbox.svelte',
      'apps/frontend/src/lib/ui/ChoiceRow.svelte',
      'apps/frontend/src/lib/ui/SegmentedControl.svelte'
    ]
  },
  {
    id: 'status',
    demo: 'status',
    icon: 'icon-[lucide--bell-dot]',
    title: 'Small signals',
    lede: 'Small parts tell the user what the state is: a label, a badge, a bar, a notice.',
    rules: [
      'A `Pill` is a short label for a status or a category. It is not a control.',
      'A `Hint` is a notice in its context. A plain `Hint` is a short note below a form or an action. A panel is not an alert.',
      '`LoadingDots` shows that content loads. Chatto does not draw rows in the shape of the content that will come.'
    ],
    sources: [
      'apps/frontend/src/lib/ui/Pill.svelte',
      'apps/frontend/src/lib/ui/Hint.svelte',
      'apps/frontend/src/lib/ui/NotificationBadge.svelte',
      'apps/frontend/src/lib/ui/ProgressBar.svelte',
      'apps/frontend/src/lib/ui/LoadingDots.svelte'
    ]
  },
  {
    id: 'containers',
    demo: 'containers',
    icon: 'icon-[lucide--panels-top-left]',
    title: 'Containers',
    lede: 'A `Panel` holds content that stays. It gives the border, the corner radius, and the title, so feature code does not make its own cards.',
    rules: [
      'A row in a panel uses `surface-box`. Do not put a panel in a panel.',
      '`EmptyState` is the placeholder for an empty collection or an empty search result.',
      'A `StatCard` shows one number with its label.'
    ],
    sources: [
      'apps/frontend/src/lib/ui/Panel.svelte',
      'apps/frontend/src/lib/ui/EmptyState.svelte',
      'apps/frontend/src/lib/ui/StatCard.svelte'
    ]
  }
];

/** The guide that holds all rules of the design system. */
export const DESIGN_GUIDE = 'apps/frontend/DESIGN_SYSTEM.md';
