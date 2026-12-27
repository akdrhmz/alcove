import { icon } from '/icons.js';

const dialog = document.querySelector('dialog');
const panel = dialog.querySelector('.panel');
let opener;
for (const button of document.querySelectorAll('[data-open]')) {
  const slot = button.querySelector('[data-icon]');
  slot.innerHTML = icon(slot.dataset.icon, 27);
  slot.setAttribute('aria-hidden', 'true');
  button.addEventListener('click', () => {
    opener = button;
    dialog.querySelector('h2').textContent = button.textContent.trim();
    panel.replaceChildren(document.getElementById(button.dataset.open).content.cloneNode(true));
    const search = panel.querySelector('#search');
    if (search) {
      const items = [...panel.querySelectorAll('.items li')];
      search.addEventListener('keydown', event => {
        if (event.key !== 'Escape') return;
        event.preventDefault();
        dialog.close();
      });
      search.addEventListener('input', () => {
        const query = search.value.trim().toLocaleLowerCase('tr');
        for (const item of items) item.hidden = !item.textContent.toLocaleLowerCase('tr').includes(query);
        panel.querySelector('.empty').hidden = items.some(item => !item.hidden);
      });
    }
    for (const radio of panel.querySelectorAll('input[name="theme"]')) {
      radio.checked = radio.value === document.documentElement.dataset.theme;
      radio.addEventListener('change', () => { if (radio.checked) document.documentElement.dataset.theme = radio.value; });
    }
    dialog.showModal();
    (search || dialog.querySelector('button')).focus();
  });
}
dialog.addEventListener('close', () => opener?.focus());
