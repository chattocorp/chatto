// Render public reference sections from package-local protoc-gen-doc JSON.
// Section order and whitespace preserve published pages.
const publicPackage = /^chatto\.(auth|discovery|api|admin|realtime)\.v1$/;
const anchor = (name) => name.replaceAll('/', '_').replace(/[^a-zA-Z0-9_-]/g, '-');
const heading = (name, level, title) => `<a id="${anchor(name)}"></a>\n\n${level} ${title}\n\n`;
const sharedLink = (name) => `/reference/connectrpc-api/types/#${anchor(name)}`;

/** Match protoc-gen-doc's nobr filter, including paragraph breaks. */
function noBreaks(text) {
  return text
    .replaceAll('\r\n', '\n')
    .split(/(?:\r|\n){2,}/)
    .map((part) => part.replace(/[\r\n]/g, ' ').replace(/ +/g, ' '))
    .join('\n\n');
}

/**
 * Render public services, supporting messages and enums into section maps.
 * Input is the JSON document from the pinned protoc-gen-doc. Reject other packages
 * and mixed packages to keep private types outside this reference and preserve local
 * type links. No files are read or written.
 */
export function renderReferenceSections(document) {
  if (
    !Array.isArray(document.files) ||
    !document.files.length ||
    document.files.some(
      (file) => !publicPackage.test(file.package) || file.package !== document.files[0].package
    )
  ) {
    throw new Error('Expected one public documentation package');
  }
  const realtime = document.files[0].package === 'chatto.realtime.v1';
  // Event-file membership preserves the public catalogue, including its enums.
  const eventTypeNames = new Set(['RealtimeEvent']);
  for (const file of document.files) {
    if (realtime && /(?:^|_)events\.proto$/.test(file.name.split('/').at(-1))) {
      for (const type of [...file.messages, ...file.enums]) {
        if (type.name === type.longName) eventTypeNames.add(type.longName);
      }
    }
  }
  // Comments are Markdown authored in proto sources. Preserve existing public
  // references there as well as references in generated field tables.
  function description(text, service) {
    if (!service && !realtime) return text;
    text = text.replace(
      /\]\(#(chatto-(?:auth|discovery|api|admin)-v1-[^)]+)\)/g,
      '](/reference/connectrpc-api/types/#$1)'
    );
    if (service)
      text = text.replace(
        /`chatto\.(auth|discovery|api|admin)\.v1\.([A-Za-z][A-Za-z0-9_]*)`/g,
        (_match, pkg, name) =>
          `[\`chatto.${pkg}.v1.${name}\`](${sharedLink(`chatto.${pkg}.v1.${name}`)})`
      );
    return text;
  }
  const messages = document.files.flatMap((file) => file.messages);
  const enums = document.files.flatMap((file) => file.enums);
  const types = new Map([...messages, ...enums].map((type) => [type.fullName, type]));
  const messageByName = new Map(messages.map((message) => [message.fullName, message]));

  function typeRef(field, service, label = field.label) {
    const prefix = label ? `${label} ` : '';
    if (types.has(field.fullType)) {
      const target = service ? sharedLink(field.fullType) : `#${anchor(field.fullType)}`;
      return `${prefix}[\`${field.longType}\`](${target})`;
    }
    // Existing service pages link public cross-package names. Supporting types
    // retain the plain names produced by the old template, as do Google types.
    if (
      service &&
      !label &&
      /^chatto\.(auth|discovery|api|admin)\.v1\.[A-Za-z][A-Za-z0-9_]*$/.test(field.longType)
    ) {
      return `${prefix}[\`${field.longType}\`](${sharedLink(field.fullType)})`;
    }
    return `\`${prefix}${field.longType}\``;
  }

  function details(message, service) {
    let content = `${description(message.description || 'No message description provided.', service)}\n\n`;
    if (message.fields.length) {
      content += '| Field | Type | Description |\n| --- | --- | --- |\n';
      for (const field of message.fields) {
        const name =
          field.isoneof && !field.oneofdecl.startsWith('_')
            ? `${field.oneofdecl}.${field.name}`
            : field.name;
        let type = typeRef(field, service);
        if (field.ismap) {
          const entry = messageByName.get(field.fullType);
          const key = entry?.fields.find((item) => item.name === 'key');
          const value = entry?.fields.find((item) => item.name === 'value');
          if (!key || !value) throw new Error(`Missing map entry: ${field.fullType}`);
          type = `map&lt;\`${key.longType}\`, ${typeRef(value, service, '')}&gt;`;
        }
        const fieldDescription = field.description
          ? description(noBreaks(field.description), service)
          : 'No field description provided.';
        content += `| \`${name}\` | ${type} | ${field.options?.deprecated ? '**Deprecated.** ' : ''}${fieldDescription}${field.defaultValue ? ` Default: \`${field.defaultValue}\`` : ''} |\n`;
      }
      content += '\n';
    }
    return content;
  }

  const services = new Map();
  for (const service of document.files.flatMap((file) => file.services)) {
    const seen = new Set();
    let content =
      heading(service.fullName, '##', service.name) +
      `${description(service.description || 'No service description provided.', true)}\n\n`;
    for (const method of service.methods) {
      content +=
        heading(`${service.fullName}-${method.name}`, '###', method.name) +
        `${description(method.description || 'No method description provided.', true)}\n\n` +
        `\`\`\`http\nPOST /api/connect/${service.fullName}/${method.name}\n\`\`\`\n\n`;
      for (const [kind, fullName] of [
        ['Input', method.requestFullType],
        ['Result', method.responseFullType]
      ]) {
        const message = messageByName.get(fullName);
        if (!message) throw new Error(`Missing method message: ${fullName}`);
        if (seen.has(fullName)) {
          content += `#### ${kind}: [${message.longName}](#${anchor(fullName)})\n\nUses the same ${kind.toLowerCase()} shape documented above.\n\n`;
        } else {
          seen.add(fullName);
          content +=
            heading(fullName, '####', `${kind}: ${message.longName}`) +
            details(message, true) +
            '\n';
        }
      }
    }
    services.set(service.name, {
      name: service.name,
      anchor: anchor(service.fullName),
      content: content.trimEnd()
    });
  }
  const supportingTypes = new Map(
    messages
      .filter(
        (message) =>
          (!/Entry$/.test(message.name) ||
            ['AdminEventLogEntry', 'PermissionTraceEntry'].includes(message.name)) &&
          (!/(?:Request|Response)$/.test(message.name) || message.name === 'PageRequest')
      )
      .map((message) => [
        anchor(message.fullName),
        {
          name: message.longName,
          anchor: anchor(message.fullName),
          content: (
            heading(message.fullName, '###', message.longName) + details(message, false)
          ).trimEnd()
        }
      ])
  );
  const enumSections = new Map(
    enums.map((type) => [
      anchor(type.fullName),
      {
        name: type.longName,
        anchor: anchor(type.fullName),
        content: (
          heading(type.fullName, '###', type.longName) +
          `${description(type.description || 'No enum description provided.', false)}\n\n| Name | Number | Description |\n| --- | --- | --- |\n` +
          type.values
            .map(
              (value) =>
                `| \`${value.name}\` | \`${value.number}\` | ${value.description ? description(noBreaks(value.description), false) : 'No value description provided.'} |\n`
            )
            .join('')
        ).trimEnd()
      }
    ])
  );
  return { services, types: supportingTypes, enums: enumSections, eventTypeNames };
}
