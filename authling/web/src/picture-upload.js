// Enhance the profile-picture form: choosing or dropping a picture uploads it
// at once and shows a preview. The listeners are delegated to the document,
// so they also work after htmx replaces the page body.
//
// Without JavaScript, the form keeps its native file input and Upload button.
// CSS selects the enhanced layout with `@media (scripting: enabled)`.

const formSelector = '[data-picture-upload]';

/** Returns the picture form on the current page, if there is one. */
function pictureForm() {
  return document.querySelector(formSelector);
}

/** Returns true when a drag carries files, not text or links. */
function carriesFiles(event) {
  return [...(event.dataTransfer?.types ?? [])].includes('Files');
}

/** Shows or clears the error below the drop zone. The server checks again. */
function showError(form, message) {
  const error = form.querySelector('[data-picture-error]');
  error.textContent = message;
  error.hidden = message === '';
}

/** Returns an error message for a file that the server would reject. */
function validate(form, file) {
  const accepted = form.querySelector('input[type="file"]').accept.split(',');
  if (!accepted.includes(file.type)) return 'Choose a JPEG, PNG, or WebP picture.';
  const maxBytes = Number(form.dataset.maxBytes);
  if (maxBytes > 0 && file.size > maxBytes) {
    return `Choose a picture of at most ${form.dataset.maxSize}.`;
  }
  return '';
}

/** Shows the chosen file in the avatar while the upload runs. */
function showPreview(form, file) {
  const avatar = form.querySelector('[data-picture-avatar]');
  const reader = new FileReader();
  // The page policy allows data: images but not blob: URLs.
  reader.addEventListener('load', () => {
    const preview = document.createElement('img');
    preview.className = 'avatar avatar-large';
    preview.alt = '';
    preview.src = String(reader.result);
    avatar.replaceChildren(preview);
  });
  reader.readAsDataURL(file);
}

/** Validates the file, then submits the form with a pending state. */
function upload(form, file) {
  const message = validate(form, file);
  showError(form, message);
  if (message) return;
  showPreview(form, file);
  form.classList.add('is-uploading');
  form.setAttribute('aria-busy', 'true');
  const choose = form.querySelector('[data-picture-choose]');
  choose.disabled = true;
  choose.textContent = 'Uploading…';
  form.submit();
}

document.addEventListener('click', (event) => {
  const choose = event.target.closest('[data-picture-choose], [data-picture-avatar]');
  const form = choose?.closest(formSelector);
  if (form && !form.classList.contains('is-uploading')) {
    form.querySelector('input[type="file"]').click();
  }
});

document.addEventListener('change', (event) => {
  const input = event.target;
  const form = input.closest?.(formSelector);
  if (form && input.type === 'file' && input.files?.length) upload(form, input.files[0]);
});

// A file dropped anywhere on the page uploads it. This also keeps a near miss
// from opening the image in the browser tab.
let dragDepth = 0;

document.addEventListener('dragenter', (event) => {
  const form = pictureForm();
  if (!form || !carriesFiles(event)) return;
  event.preventDefault();
  dragDepth += 1;
  form.classList.add('is-dragging');
});

document.addEventListener('dragover', (event) => {
  if (!pictureForm() || !carriesFiles(event)) return;
  event.preventDefault();
  event.dataTransfer.dropEffect = 'copy';
});

document.addEventListener('dragleave', (event) => {
  const form = pictureForm();
  if (!form || !carriesFiles(event)) return;
  dragDepth = Math.max(0, dragDepth - 1);
  if (dragDepth === 0) form.classList.remove('is-dragging');
});

document.addEventListener('drop', (event) => {
  const form = pictureForm();
  if (!form || !carriesFiles(event)) return;
  event.preventDefault();
  dragDepth = 0;
  form.classList.remove('is-dragging');
  const file = event.dataTransfer.files[0];
  if (!file || form.classList.contains('is-uploading')) return;
  // Put the file in the input, so the native form submission carries it.
  const transfer = new DataTransfer();
  transfer.items.add(file);
  form.querySelector('input[type="file"]').files = transfer.files;
  upload(form, file);
});
