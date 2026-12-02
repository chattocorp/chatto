// Enhance the picture zone of the profile form. Choosing or dropping a
// picture, or selecting Remove, only changes a local preview; Save profile
// submits the change with the names. Undo returns to the saved picture.
// The listeners are delegated to the document, so they also work after htmx
// replaces the page body.
//
// Without JavaScript, the zone keeps its native file input and a Remove
// checkbox. CSS selects the enhanced layout with `@media (scripting: enabled)`.

const zoneSelector = '[data-picture-upload]';

/** Returns the picture zone on the current page, if there is one. */
function pictureZone() {
  return document.querySelector(zoneSelector);
}

/** Returns true when a drag carries files, not text or links. */
function carriesFiles(event) {
  return [...(event.dataTransfer?.types ?? [])].includes('Files');
}

function fileInput(zone) {
  return zone.querySelector('input[type="file"]');
}

/** Shows or clears the error in the zone. The server checks again. */
function showError(zone, message) {
  const error = zone.querySelector('[data-picture-error]');
  error.textContent = message;
  error.hidden = message === '';
}

/** Returns an error message for a file that the server would reject. */
function validate(zone, file) {
  const accepted = fileInput(zone).accept.split(',');
  if (!accepted.includes(file.type)) return 'Choose a JPEG, PNG, or WebP picture.';
  const maxBytes = Number(zone.dataset.maxBytes);
  if (maxBytes > 0 && file.size > maxBytes) {
    return `Choose a picture of at most ${zone.dataset.maxSize}.`;
  }
  return '';
}

/**
 * Replaces the avatar with a preview, or with the generic placeholder when
 * src is empty. The first change keeps the saved avatar for Undo.
 */
function showAvatar(zone, src) {
  const avatar = zone.querySelector('[data-picture-avatar]');
  const current = avatar.querySelector('.avatar');
  zone.savedAvatar ??= current.cloneNode(true);
  let next;
  if (src) {
    next = document.createElement('img');
    next.className = 'avatar avatar-large';
    next.alt = 'New profile picture';
    next.src = src;
  } else {
    next = document.createElement('span');
    next.className = 'avatar avatar-empty avatar-large';
    next.setAttribute('aria-hidden', 'true');
    const icon = document.createElement('span');
    icon.className = 'iconify uil--user';
    next.append(icon);
  }
  current.replaceWith(next);
}

/** Shows the pending state: the Undo button and the "not saved" note. */
function setPending(zone, pending) {
  zone.classList.toggle('is-pending', pending);
  zone.querySelector('[data-picture-status]').hidden = !pending;
  zone.querySelector('[data-picture-undo]').hidden = !pending;
  const remove = zone.querySelector('[data-picture-remove]');
  if (remove) remove.hidden = pending;
}

/** Stages a chosen file: validates it and shows a local preview. */
function stage(zone, file) {
  const message = validate(zone, file);
  if (message) {
    // Return to the saved state, so the preview never shows a picture that
    // Save profile would not submit.
    undo(zone);
    showError(zone, message);
    return;
  }
  showError(zone, '');
  const removeInput = zone.querySelector('[data-picture-remove-input]');
  if (removeInput) removeInput.checked = false;
  // The page policy allows data: images but not blob: URLs.
  const reader = new FileReader();
  reader.addEventListener('load', () => showAvatar(zone, String(reader.result)));
  reader.readAsDataURL(file);
  setPending(zone, true);
}

/** Marks the saved picture for removal on Save profile. */
function stageRemoval(zone) {
  fileInput(zone).value = '';
  zone.querySelector('[data-picture-remove-input]').checked = true;
  showError(zone, '');
  showAvatar(zone, '');
  setPending(zone, true);
}

/** Returns to the saved picture. */
function undo(zone) {
  fileInput(zone).value = '';
  const removeInput = zone.querySelector('[data-picture-remove-input]');
  if (removeInput) removeInput.checked = false;
  showError(zone, '');
  if (zone.savedAvatar) {
    zone
      .querySelector('[data-picture-avatar] .avatar')
      .replaceWith(zone.savedAvatar.cloneNode(true));
  }
  setPending(zone, false);
}

document.addEventListener('click', (event) => {
  const zone = event.target.closest(zoneSelector);
  if (!zone) return;
  if (event.target.closest('[data-picture-choose], [data-picture-avatar]')) fileInput(zone).click();
  else if (event.target.closest('[data-picture-remove]')) stageRemoval(zone);
  else if (event.target.closest('[data-picture-undo]')) undo(zone);
});

document.addEventListener('change', (event) => {
  const input = event.target;
  const zone = input.closest?.(zoneSelector);
  if (zone && input.type === 'file' && input.files?.length) stage(zone, input.files[0]);
});

// A file dropped anywhere on the page is staged. This also keeps a near miss
// from opening the image in the browser tab.
let dragDepth = 0;

document.addEventListener('dragenter', (event) => {
  const zone = pictureZone();
  if (!zone || !carriesFiles(event)) return;
  event.preventDefault();
  dragDepth += 1;
  zone.classList.add('is-dragging');
});

document.addEventListener('dragover', (event) => {
  if (!pictureZone() || !carriesFiles(event)) return;
  event.preventDefault();
  event.dataTransfer.dropEffect = 'copy';
});

document.addEventListener('dragleave', (event) => {
  const zone = pictureZone();
  if (!zone || !carriesFiles(event)) return;
  dragDepth = Math.max(0, dragDepth - 1);
  if (dragDepth === 0) zone.classList.remove('is-dragging');
});

document.addEventListener('drop', (event) => {
  const zone = pictureZone();
  if (!zone || !carriesFiles(event)) return;
  event.preventDefault();
  dragDepth = 0;
  zone.classList.remove('is-dragging');
  const file = event.dataTransfer.files[0];
  if (!file) return;
  // Put the file in the input, so Save profile submits it.
  const transfer = new DataTransfer();
  transfer.items.add(file);
  fileInput(zone).files = transfer.files;
  stage(zone, file);
});
