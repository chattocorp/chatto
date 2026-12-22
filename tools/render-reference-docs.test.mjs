// Exercise the public reference renderer without generated scratch files.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { renderReferenceSections } from './render-reference-docs.mjs';

const full = (name) => `chatto.discovery.v1.${name}`;
const message = (name, fields = []) => ({
  name,
  longName: name,
  fullName: full(name),
  description: 'Message.',
  fields
});
const field = (name, longType = 'string', extra = {}) => ({
  name,
  longType,
  fullType: longType,
  label: '',
  description: 'First line\nsecond line.',
  isoneof: false,
  oneofdecl: '',
  defaultValue: '',
  ...extra
});
const method = (name, request = 'QueryRequest', response = 'QueryResponse') => ({
  name,
  description: 'Read metadata.',
  requestFullType: full(request),
  responseFullType: full(response)
});
function document(messages, methods = [method('Get')]) {
  return {
    files: [
      {
        package: 'chatto.discovery.v1',
        messages,
        enums: [],
        services: [
          {
            name: 'ServerDiscoveryService',
            fullName: full('ServerDiscoveryService'),
            description: 'Discovery.',
            methods
          }
        ]
      }
    ]
  };
}
const serviceContent = (input) =>
  renderReferenceSections(input).services.get('ServerDiscoveryService').content;

test('renders complete service sections directly, with stable anchors and whitespace', () => {
  assert.equal(
    serviceContent(document([message('QueryRequest'), message('QueryResponse')])),
    '<a id="chatto-discovery-v1-ServerDiscoveryService"></a>\n\n## ServerDiscoveryService\n\nDiscovery.\n\n' +
      '<a id="chatto-discovery-v1-ServerDiscoveryService-Get"></a>\n\n### Get\n\nRead metadata.\n\n' +
      '```http\nPOST /api/connect/chatto.discovery.v1.ServerDiscoveryService/Get\n```\n\n' +
      '<a id="chatto-discovery-v1-QueryRequest"></a>\n\n#### Input: QueryRequest\n\nMessage.\n\n\n' +
      '<a id="chatto-discovery-v1-QueryResponse"></a>\n\n#### Result: QueryResponse\n\nMessage.'
  );
});

test('links local and cross-package service fields once, leaving Google types plain', () => {
  const content = serviceContent(
    document([
      message('QueryRequest'),
      message('QueryResponse', [
        field('features', 'Feature', { fullType: full('Feature'), label: 'repeated' }),
        field('profile', 'chatto.api.v1.ServerPublicProfile'),
        field('time', 'google.protobuf.Timestamp')
      ]),
      message('Feature')
    ])
  );
  assert.ok(
    content.includes(
      '| `features` | repeated [`Feature`](/reference/connectrpc-api/types/#chatto-discovery-v1-Feature) |'
    )
  );
  assert.ok(
    content.includes(
      '| `profile` | [`chatto.api.v1.ServerPublicProfile`](/reference/connectrpc-api/types/#chatto-api-v1-ServerPublicProfile) |'
    )
  );
  assert.ok(content.includes('| `time` | `google.protobuf.Timestamp` |'));
  assert.ok(!content.includes('[[`'));
});

test('one anchor covers a message reused as input and result across methods', () => {
  const content = serviceContent(
    document(
      [message('Shared')],
      [method('First', 'Shared', 'Shared'), method('Second', 'Shared', 'Shared')]
    )
  );
  assert.equal(content.match(/<a id="chatto-discovery-v1-Shared"><\/a>/g).length, 1);
  assert.equal(content.match(/Uses the same result shape documented above\./g).length, 2);
  assert.equal(content.match(/Uses the same input shape documented above\./g).length, 1);
});

test('preserves optional fields, explicit oneofs, deprecated/default values and paragraphs', () => {
  const content = serviceContent(
    document([
      message('QueryRequest', [
        field('locale', 'string', { label: 'optional', isoneof: true, oneofdecl: '_locale' }),
        field('id', 'string', {
          isoneof: true,
          oneofdecl: 'target',
          options: { deprecated: true },
          defaultValue: 'none'
        }),
        field('paragraph', 'string', { description: 'One\r\nline.\n\nNext\nparagraph.' })
      ]),
      message('QueryResponse')
    ])
  );
  assert.ok(content.includes('| `locale` | `optional string` | First line second line. |'));
  assert.ok(
    content.includes(
      '| `target.id` | `string` | **Deprecated.** First line second line. Default: `none` |'
    )
  );
  assert.ok(content.includes('One line.\n\nNext paragraph.'));
});

test('supporting types retain order and plain external names; enum and map links resolve', () => {
  const input = document([
    message('QueryRequest'),
    message('QueryResponse'),
    message('Zebra', [field('profile', 'chatto.api.v1.ServerPublicProfile')]),
    message('Alpha', [field('items', 'ItemsEntry', { ismap: true, fullType: full('ItemsEntry') })]),
    message('ItemsEntry', [field('key'), field('value', 'Status', { fullType: full('Status') })])
  ]);
  input.files[0].enums.push({
    name: 'Status',
    longName: 'Status',
    fullName: full('Status'),
    description: 'State.',
    values: [{ name: 'UNKNOWN', number: 0, description: 'Unknown\nstate.' }]
  });
  const sections = renderReferenceSections(input);
  assert.deepEqual(
    [...sections.types.keys()],
    ['chatto-discovery-v1-Zebra', 'chatto-discovery-v1-Alpha']
  );
  assert.ok(
    sections.types
      .get('chatto-discovery-v1-Zebra')
      .content.includes('| `profile` | `chatto.api.v1.ServerPublicProfile` |')
  );
  assert.ok(
    sections.types
      .get('chatto-discovery-v1-Alpha')
      .content.includes('map&lt;`string`, [`Status`](#chatto-discovery-v1-Status)&gt;')
  );
  assert.ok(
    sections.enums
      .get('chatto-discovery-v1-Status')
      .content.includes('| `UNKNOWN` | `0` | Unknown state. |')
  );
});

test('rejects private packages and missing method messages rather than publishing incomplete docs', () => {
  assert.throws(
    () => renderReferenceSections({ files: [{ package: 'chatto.core.evt.v1' }] }),
    /Expected one public documentation package/
  );
  assert.throws(
    () => renderReferenceSections(document([message('QueryRequest')])),
    /Missing method message: chatto.discovery.v1.QueryResponse/
  );
});

// Move compact fixtures between packages so assertions exercise package-local lookup.
function inPackage(input, name) {
  return JSON.parse(JSON.stringify(input).replaceAll('chatto.discovery.v1', `chatto.${name}.v1`));
}

test('all RPC packages preserve reused method types and cross-package labels and comments', () => {
  for (const pkg of ['auth', 'discovery', 'api', 'admin']) {
    const external = pkg === 'api' ? 'chatto.auth.v1.Public' : 'chatto.api.v1.Public';
    const input = inPackage(
      document(
        [
          message('QueryRequest', [
            field('plain', external),
            field('many', external, { label: 'repeated' }),
            field('optional', external, { label: 'optional' }),
            field('nested', `${external}.Nested`)
          ]),
          message('QueryResponse')
        ],
        [method('First'), method('Second')]
      ),
      pkg
    );
    const source = input.files[0];
    const comment = '`chatto.api.v1.Public` and [public](#chatto-api-v1-Public)';
    source.services[0].description = comment;
    source.services[0].methods[0].description = comment;
    source.messages[0].description = comment;
    source.messages[0].fields[0].description = comment;
    const content = renderReferenceSections(input).services.get('ServerDiscoveryService').content;
    assert.ok(
      content.includes(
        `| \`plain\` | [\`${external}\`](/reference/connectrpc-api/types/#${external.replaceAll('.', '-')}) |`
      )
    );
    assert.ok(content.includes(`| \`nested\` | \`${external}.Nested\` |`));
    for (const label of ['repeated', 'optional']) {
      assert.ok(content.includes(`\`${label} ${external}\``));
    }
    assert.equal(
      content.match(/\[public\]\(\/reference\/connectrpc-api\/types\/#chatto-api-v1-Public\)/g)
        .length,
      4
    );
    assert.equal(
      content.match(
        /\[`chatto.api.v1.Public`\]\(\/reference\/connectrpc-api\/types\/#chatto-api-v1-Public\)/g
      ).length >= 4,
      true
    );
    assert.ok(content.includes(`#### Input: [QueryRequest](#chatto-${pkg}-v1-QueryRequest)`));
    assert.ok(content.includes(`#### Result: [QueryResponse](#chatto-${pkg}-v1-QueryResponse)`));
  }
});

test('map entries stay in lookup; public Entry exceptions and nested names stay in output', () => {
  const nested = { ...message('Inner'), longName: 'Outer.Inner', fullName: full('Outer.Inner') };
  const input = document([
    message('QueryRequest'),
    message('QueryResponse'),
    message('AdminEventLogEntry'),
    message('PermissionTraceEntry'),
    message('PageRequest'),
    message('Outer', [
      field('items', 'ItemsEntry', { ismap: true, fullType: full('ItemsEntry'), label: 'repeated' })
    ]),
    message('ItemsEntry', [
      field('key'),
      field('value', 'Outer.Inner', { fullType: nested.fullName, label: 'repeated' })
    ]),
    nested
  ]);
  const sections = renderReferenceSections(input);
  assert.deepEqual(
    [...sections.types.values()].map((item) => item.name),
    ['AdminEventLogEntry', 'PermissionTraceEntry', 'PageRequest', 'Outer', 'Outer.Inner']
  );
  assert.ok(
    sections.types
      .get('chatto-discovery-v1-Outer')
      .content.includes('map&lt;`string`, [`Outer.Inner`](#chatto-discovery-v1-Outer-Inner)&gt;')
  );
  assert.ok(
    sections.types.get('chatto-discovery-v1-Outer-Inner').content.includes('### Outer.Inner')
  );
  input.files[0].messages = input.files[0].messages.filter((item) => item.name !== 'ItemsEntry');
  assert.throws(() => renderReferenceSections(input), /Missing map entry/);
});

test('realtime catalogue uses public event file metadata, keeps protocol types and external names plain', () => {
  const comment = '[public](#chatto-api-v1-Public) and `chatto.api.v1.Public`';
  const event = { ...message('Changed'), description: comment };
  const state = {
    name: 'State',
    longName: 'State',
    fullName: full('State'),
    description: comment,
    values: [{ name: 'UNKNOWN', number: 0, description: comment }]
  };
  const file = (name, messages, enums = []) => ({
    name,
    package: 'chatto.discovery.v1',
    messages,
    enums,
    services: []
  });
  const input = inPackage(
    {
      files: [
        file('chatto/realtime/v1/protocol.proto', [
          message('RealtimeEvent'),
          message('Frame', [field('external', 'chatto.api.v1.Public')])
        ]),
        file('chatto/realtime/v1/events.proto', [event], [state]),
        file('chatto/realtime/v1/room_events.proto', [message('RoomChanged')]),
        file('chatto/realtime/v1/not_events_extra.proto', [message('ProtocolEvent')])
      ]
    },
    'realtime'
  );
  const sections = renderReferenceSections(input);
  assert.deepEqual(
    [...sections.eventTypeNames],
    ['RealtimeEvent', 'Changed', 'State', 'RoomChanged']
  );
  assert.ok(
    sections.types.get('chatto-realtime-v1-Frame').content.includes('`chatto.api.v1.Public`')
  );
  for (const content of [
    sections.types.get('chatto-realtime-v1-Changed').content,
    sections.enums.get('chatto-realtime-v1-State').content
  ]) {
    assert.ok(content.includes('[public](/reference/connectrpc-api/types/#chatto-api-v1-Public)'));
    assert.ok(content.includes('and `chatto.api.v1.Public`'));
    assert.ok(!content.includes('](#chatto-api-v1-Public)'));
  }
  input.files.push({ package: 'chatto.core.evt.v1' });
  assert.throws(() => renderReferenceSections(input), /Expected one public documentation package/);
  input.files.at(-1).package = 'chatto.api.v1';
  assert.throws(() => renderReferenceSections(input), /Expected one public documentation package/);
});
