// Nothing is deleted with one click: a second question names what goes, and an
// Undo follows. Used by every page.

// Resolves to true only after a click on the button that names the action.
function confirmDelete(title, detail = '', action = 'Delete') {
  const make = (tag, className, text) => Object.assign(document.createElement(tag), { className, textContent: text });
  const dialog = make('dialog', 'confirm', '');
  const heading = make('h2', '', title);
  heading.id = 'confirm-title';
  dialog.setAttribute('role', 'alertdialog');
  dialog.setAttribute('aria-labelledby', heading.id);
  const cancel = make('button', 'secondary', 'Cancel');
  const go = make('button', 'delete', action);
  cancel.type = go.type = 'button';
  // Enter pressed twice must not delete anything.
  cancel.autofocus = true;
  const buttons = make('div', 'buttons', '');
  buttons.append(cancel, go);
  dialog.append(heading, ...detail ? [make('p', '', detail)] : [], buttons);
  document.body.append(dialog);
  return new Promise((resolve) => {
    const answer = (yes) => {
      dialog.remove();
      resolve(yes);
    };
    cancel.addEventListener('click', () => answer(false));
    go.addEventListener('click', () => answer(true));
    dialog.addEventListener('close', () => answer(false)); // Escape
    dialog.showModal();
  });
}

let undoBar;
// Shows what was deleted with an Undo button, until it is closed or something
// else is deleted. undo runs after the click.
function offerUndo(text, undo) {
  undoBar?.remove();
  const bar = document.createElement('div');
  bar.className = 'undo-bar';
  bar.setAttribute('role', 'status');
  // Above an open dialog too.
  bar.popover = 'manual';
  const message = document.createElement('span');
  message.textContent = text;
  const button = Object.assign(document.createElement('button'), { type: 'button', textContent: 'Undo' });
  const close = Object.assign(document.createElement('button'), { type: 'button', textContent: '×', ariaLabel: 'Close' });
  button.addEventListener('click', () => {
    bar.remove();
    undo();
  });
  close.addEventListener('click', () => bar.remove());
  bar.append(message, button, close);
  // A modal dialog makes everything outside of it inert.
  const dialog = [...document.querySelectorAll('dialog:modal')].at(-1);
  (dialog ?? document.body).append(bar);
  bar.showPopover();
  dialog?.addEventListener('close', () => {
    if (!bar.isConnected) return;
    document.body.append(bar);
    bar.showPopover();
  }, { once: true });
  undoBar = bar;
}
