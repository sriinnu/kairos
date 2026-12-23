// What to do when the Kairos program is missing or too old, for every page of the
// extension. The page itself shows and hides #setup.
const DOWNLOAD = 'https://github.com/sriinnu/kairos/releases/latest';

{
  const element = (name, props, ...children) => {
    const made = Object.assign(document.createElement(name), props);
    made.append(...children);
    return made;
  };
  const download = () => element('a', { href: DOWNLOAD, target: '_blank', rel: 'noopener', className: 'primary download', textContent: 'Download Kairos' });

  const windows = navigator.platform.startsWith('Win');
  document.getElementById('setup').replaceChildren(
    element(document.querySelector('h1') ? 'h2' : 'h1', { textContent: 'Install Kairos on this computer' }),
    element('p', { textContent: 'This extension needs the Kairos program, which keeps your hours on this computer. Install it, then open this again.' }),
    download(),
    element('details', {},
      element('summary', { textContent: 'I have Kairos already' }),
      element('p', { textContent: `Run this once in ${windows ? 'PowerShell' : 'Terminal'}, in the folder with the Kairos program:` }),
      element('pre', { textContent: windows ? '.\\kairos.exe browser install' : './kairos browser install' })),
  );

  // background.js compares the versions at every answer.
  const notice = element('div', { id: 'update', hidden: true });
  document.body.prepend(notice);
  const showNotice = (behind) => {
    notice.hidden = !behind;
    if (behind === 'program') notice.replaceChildren('The Kairos program is older than this extension, so new things may not work. Your hours stay when you update. ', download());
    if (behind === 'extension') notice.replaceChildren('This extension is older than the Kairos program. Press the round arrow on the Kairos card in your browser’s extensions page.');
  };
  chrome.storage.local.get('behind').then(({ behind }) => showNotice(behind));
  chrome.storage.onChanged.addListener(({ behind }) => behind && showNotice(behind.newValue));
}
