export function download(name, body, type = 'application/json') {
  const href = URL.createObjectURL(new Blob([body], {
    type
  }));
  const link = document.createElement('a');
  link.href = href;
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(href), 1000);
}
// Downloads an already-created Blob; the same Blob/URL feeds the preview
// player so audition and download are guaranteed to be the same draft.
export function downloadBlob(name, blob) {
  const href = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = href;
  link.download = name;
  link.click();
  setTimeout(() => URL.revokeObjectURL(href), 4000);
}
export function fileLink(name, data, mime, label) {
  const link = document.createElement('a');
  link.download = name;
  link.href = `data:${mime};base64,${data}`;
  link.textContent = label;
  return link;
}
