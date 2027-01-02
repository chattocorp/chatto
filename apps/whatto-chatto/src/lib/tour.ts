// The text of the overview page. The page shows it, the command palette
// indexes it, and the build checks each record that it names.

/** A part of the overview with the records that support it. */
export interface TourItem {
  icon: string;
  title: string;
  /** Plain text. A word between backticks is shown as code. */
  text: string;
  /** The records that decide or describe what the text says. */
  refs: string[];
  /** The slug of the deep-dive chapter that explains this part in detail. */
  more: string;
}

/** A section of the overview page that the command palette can open. */
export interface TourSection {
  id: string;
  label: string;
}

export const SECTIONS: TourSection[] = [
  { id: 'short', label: 'The short version' },
  { id: 'journey', label: 'Follow one message' },
  { id: 'data', label: 'Where data goes' },
  { id: 'replicas', label: 'More than one server' },
  { id: 'scaling', label: 'How Chatto scales' },
  { id: 'api', label: 'The public API' },
  { id: 'deep-dives', label: 'Deep dives' }
];

/** The four ideas that explain most of Chatto. */
export const IDEAS: TourItem[] = [
  {
    icon: 'icon-[lucide--package]',
    title: 'One program',
    text: 'Chatto is one executable file. It contains the server, the web app, and the data store. You give it a port and a data directory.',
    refs: ['ADR-002', 'ADR-018'],
    more: 'one-program'
  },
  {
    icon: 'icon-[lucide--scroll-text]',
    title: 'One log of facts',
    text: 'Each change is a fact: a user posted a message, a member joined a room. Chatto appends each fact to one ordered log, the `EVT` stream. This log is the source of truth.',
    refs: ['ADR-033', 'ADR-034'],
    more: 'the-log-of-facts'
  },
  {
    icon: 'icon-[lucide--layers]',
    title: 'State is computed',
    text: 'Projections read the log and build the current state in memory: the rooms, the members, the timelines. Chatto can discard a projection and build it again from the log.',
    refs: ['ADR-088', 'ADR-054'],
    more: 'projections'
  },
  {
    icon: 'icon-[lucide--radio]',
    title: 'Changes arrive live',
    text: 'The app keeps one WebSocket open for the active server. It checks other servers at intervals. The server sends each new event that the user is permitted to see.',
    refs: ['ADR-042', 'FDR-045'],
    more: 'realtime'
  }
];

/** What happens between the Enter key and the message on another screen. */
export const JOURNEY: TourItem[] = [
  {
    icon: 'icon-[lucide--send]',
    title: 'The app sends a request',
    text: 'You press Enter. The app calls the public API of the server. The API uses ConnectRPC with protobuf messages.',
    refs: ['ADR-042', 'ADR-044'],
    more: 'realtime'
  },
  {
    icon: 'icon-[lucide--shield-check]',
    title: 'The server checks the request',
    text: 'The API handler identifies the user. Then the core checks that the user is a member of the room and has the permission to post.',
    refs: ['ADR-087', 'ADR-052', 'ADR-115'],
    more: 'permissions'
  },
  {
    icon: 'icon-[lucide--lock]',
    title: 'The text is encrypted',
    text: 'Chatto encrypts the message text with a key that belongs to the author. Deleting the account ends normal access immediately. Chatto destroys the key after the configured delay.',
    refs: ['ADR-007'],
    more: 'encryption-and-deletion'
  },
  {
    icon: 'icon-[lucide--scroll-text]',
    title: 'The message becomes a fact',
    text: 'Chatto appends the message to the `EVT` stream. The append succeeds only if no other fact changed the room during the check. If one did, Chatto does the check and the append again.',
    refs: ['ADR-016', 'ADR-034', 'ADR-008'],
    more: 'the-log-of-facts'
  },
  {
    icon: 'icon-[lucide--layers]',
    title: 'Projections apply the fact',
    text: 'Each projection reads the new fact and updates its state in memory. The request waits until the projections have applied the fact. Thus the author always sees their own message.',
    refs: ['ADR-033', 'ADR-088'],
    more: 'projections'
  },
  {
    icon: 'icon-[lucide--radio]',
    title: 'Everyone gets the message',
    text: 'JetStream publishes each committed fact again on a live subject. One hub in each server process receives it. For each live connection, the server checks that the user is permitted to see the event, and then sends it through the WebSocket.',
    refs: ['ADR-049', 'ADR-093', 'FDR-045'],
    more: 'realtime'
  }
];

/** A place where the server keeps data. */
export interface Store {
  /** The name of the NATS resource. */
  name: string;
  text: string;
  refs: string[];
}

export const STORES: Store[] = [
  { name: 'EVT', text: 'The durable history of the domain: every fact.', refs: ['ADR-034'] },
  {
    name: 'RUNTIME_STATE',
    text: 'Operational records of which only the latest value is important.',
    refs: ['ADR-036']
  },
  {
    name: 'ENCRYPTION_KEYS',
    text: 'The keys that protect user keys and private moderation case keys.',
    refs: ['ADR-007']
  },
  {
    name: 'SERVER_ASSETS',
    text: 'Files and images. A server can use S3 as an alternative.',
    refs: ['ADR-021']
  },
  {
    name: 'UPLOAD_CHUNKS',
    text: 'Temporary parts of uploads through Chatto. They expire automatically and stay out of backups.',
    refs: ['ADR-021']
  },
  { name: 'JOBS', text: 'The facts of durable background jobs.', refs: ['ADR-123'] },
  { name: 'NOTIFICATIONS', text: 'The lifecycle of each notification.', refs: ['ADR-076'] },
  { name: 'LOG', text: 'Operational records that the server retains.', refs: ['ADR-098'] },
  {
    name: 'PROJECTION_SNAPSHOTS',
    text: 'Derived data that Chatto can discard, as is `ASSET_CACHE`.',
    refs: ['ADR-050']
  },
  { name: 'MEMORY_CACHE', text: 'Volatile state that the server processes share.', refs: [] }
];

/** The records that the section about replicas names. */
export const REPLICA_REFS = ['ADR-073', 'ADR-115'];

/** The slug of the chapter about more than one process. */
export const REPLICA_MORE = 'more-than-one-process';

/** The records that the section about scaling names. */
export const SCALING_REFS = ['ADR-110', 'ADR-049', 'ADR-041'];

/** The slug of the chapter about scaling. */
export const SCALING_MORE = 'how-chatto-scales';

/** The records that the section about the public API names. */
export const API_REFS = ['ADR-042', 'ADR-045', 'ADR-093'];

/** The slug of the chapter about the public API. */
export const API_MORE = 'the-public-api';

/** Every chapter slug that the overview links to. */
export const TOUR_CHAPTERS: string[] = [
  ...new Set(
    [...IDEAS, ...JOURNEY].map((item) => item.more).concat(REPLICA_MORE, SCALING_MORE, API_MORE)
  )
];

/** Every record ID that the overview names. */
export const TOUR_REFS: string[] = [
  ...new Set(
    [...IDEAS, ...JOURNEY, ...STORES]
      .flatMap((item) => item.refs)
      .concat(REPLICA_REFS, SCALING_REFS, API_REFS)
  )
];
