// Read from this installation each time. Browser storage can survive a change
// of the unpacked folder and must never carry the pairing into another copy.
async function nativePairing() {
  let pairToken;
  try {
    const response = await fetch(chrome.runtime.getURL('kairos-pairing.txt'), { cache: 'no-store' });
    if (response.ok) pairToken = await response.text();
  } catch {
    // An unpacked folder that has never been installed has no pairing file.
  }
  if (!/^[0-9a-f]{64}$/.test(pairToken)) {
    throw new Error('Run kairos browser install from the latest Kairos folder and reload its extension.');
  }
  return { clientVersion: chrome.runtime.getManifest().version, pairToken };
}
