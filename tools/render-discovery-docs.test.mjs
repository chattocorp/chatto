// Exercise the structured discovery renderer without generated scratch files.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { renderDiscoverySections } from './render-discovery-docs.mjs';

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
  renderDiscoverySections(input).services.get('ServerDiscoveryService').content;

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
  const sections = renderDiscoverySections(input);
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
    () => renderDiscoverySections({ files: [{ package: 'chatto.core.evt.v1' }] }),
    /Expected only chatto.discovery.v1/
  );
  assert.throws(
    () => renderDiscoverySections(document([message('QueryRequest')])),
    /Missing method message: chatto.discovery.v1.QueryResponse/
  );
});
