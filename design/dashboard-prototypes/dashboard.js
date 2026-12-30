(() => {
  const menu = document.querySelector('#nav');
  const menuButton = document.querySelector('#menuToggle');
  const navigation = document.querySelectorAll('.nav button, .mobile-bottom button');
  const childPicker = document.querySelector('#childDropdown');
  const childButton = document.querySelector('#childTrigger');
  const backdrop = document.querySelector('#modalBackdrop');
  const dialog = backdrop.querySelector('[role="dialog"]');
  const dialogBody = document.querySelector('#modalBody');
  const dialogTitle = document.querySelector('#modalTitle');
  const closeButton = document.querySelector('#modalClose');
  const behindDialog = document.querySelectorAll('.topbar, .shell, .mobile-bottom');
  const isVisible = element => element?.getClientRects().length && getComputedStyle(element).visibility === 'visible';
  const menuIsVisible = () => Boolean(isVisible(menuButton));
  let modalOpen = false;
  let lastDialogTitle;
  let returnFocus;
  let fieldCount = 0;

  function syncNavigation() {
    if (!menuIsVisible() && menu.classList.contains('open')) menu.classList.remove('open');
    menuButton.setAttribute('aria-expanded', menu.classList.contains('open'));
    navigation.forEach(button => {
      if (button.classList.contains('active')) button.setAttribute('aria-current', 'page');
      else button.removeAttribute('aria-current');
    });
    if (childPicker) childButton.setAttribute('aria-expanded', childPicker.classList.contains('open'));
  }

  function syncDialog() {
    const open = backdrop.classList.contains('show');
    if (open) {
      if (!modalOpen) {
        returnFocus = document.activeElement;
        behindDialog.forEach(element => { element.inert = true; });
      }
      const title = dialogTitle.textContent;
      if (!modalOpen || title !== lastDialogTitle) dialogBody.scrollTop = 0;
      dialogBody.querySelectorAll('label:not([for])').forEach(label => {
        const field = label.nextElementSibling;
        if (label.control || !field?.matches('input:not([type="hidden"]), select, textarea')) return;
        if (!field.id) field.id = 'dialog-field-' + (++fieldCount);
        label.htmlFor = field.id;
      });
      if (!dialog.contains(document.activeElement)) dialog.focus({ preventScroll: true });
      lastDialogTitle = title;
    } else if (modalOpen) {
      behindDialog.forEach(element => { element.inert = false; });
      if (isVisible(returnFocus)) returnFocus.focus({ preventScroll: true });
      else if (document.activeElement === document.body) {
        const activePageButton = [...navigation].find(button => button.classList.contains('active') && isVisible(button));
        (activePageButton ?? menuButton).focus({ preventScroll: true });
      }
    }
    modalOpen = open;
  }

  dialog.tabIndex = -1;
  const observeClass = (elements, callback) => {
    const observer = new MutationObserver(callback);
    elements.forEach(element => observer.observe(element, { attributeFilter: ['class'] }));
    callback();
  };
  observeClass([menu, ...navigation, ...(childPicker ? [childPicker] : [])], syncNavigation);
  observeClass([backdrop], syncDialog);
  new MutationObserver(syncDialog).observe(dialog, { childList: true, subtree: true });
  window.matchMedia('(max-width: 1060px)').addEventListener('change', syncNavigation);

  const uploadAreas = '.upload-box, .library-upload-picker, #chatForm';
  function handleFileDrop(event) {
    if (event.defaultPrevented || !event.dataTransfer?.types.includes('Files')) return;
    const area = event.target.closest(uploadAreas);
    if (!area && event.target.matches('input[type="file"]:enabled')) return;
    event.preventDefault();
    if (!area) {
      event.dataTransfer.dropEffect = 'none';
      return;
    }
    const input = area.querySelector('input[type="file"]:enabled');
    if (!input) return;
    if (event.type === 'dragover') {
      event.dataTransfer.dropEffect = 'copy';
      area.classList.add('drag-over');
      return;
    }
    area.classList.remove('drag-over');
    const files = event.dataTransfer.files;
    if (!files.length) return;
    if (!input.multiple && files.length > 1) {
      toast('Перетащите один файл');
      return;
    }
    input.files = files;
    input.dispatchEvent(new Event('change', { bubbles: true }));
  }
  document.addEventListener('dragover', handleFileDrop);
  document.addEventListener('drop', handleFileDrop);
  document.addEventListener('dragleave', event => {
    const area = event.target.closest(uploadAreas);
    if (area && !area.contains(event.relatedTarget)) area.classList.remove('drag-over');
  });

  document.addEventListener('click', event => {
    const target = event.target;
    if (!(target instanceof Element)) return;
    if (!menu.contains(target) && !menuButton.contains(target)) menu.classList.remove('open');
    if (menuIsVisible() && target.closest('#nav button[data-page]')) {
      const heading = document.querySelector('.tab-page.active h1, .tab-page.active h2') ?? document.querySelector('#pageTitle');
      if (heading) {
        heading.tabIndex = -1;
        heading.focus({ preventScroll: true });
      }
    }
  });

  document.addEventListener('keydown', event => {
    if (event.key === 'Escape') {
      if (modalOpen) {
        event.preventDefault();
        closeButton.click();
      } else if (childPicker?.classList.contains('open')) {
        childPicker.classList.remove('open');
        childButton.focus();
      } else if (menu.classList.contains('open')) {
        menu.classList.remove('open');
        menuButton.focus();
      }
    }
    if (event.key !== 'Tab' || !modalOpen) return;
    const controls = [...dialog.querySelectorAll('button, input, select, textarea, a[href], iframe, [tabindex]')]
      .filter(control => !control.matches(':disabled') && control.tabIndex >= 0 && isVisible(control));
    const first = controls[0];
    const last = controls.at(-1);
    const active = document.activeElement;
    if (!controls.includes(active) || (event.shiftKey ? active === first : active === last)) {
      event.preventDefault();
      (event.shiftKey ? last : first)?.focus();
    }
  });
})();
