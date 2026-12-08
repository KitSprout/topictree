// Copy buttons: copy the command next to the button and say so.
document.querySelectorAll('.install button').forEach(function (button) {
  button.addEventListener('click', function () {
    var code = button.parentNode.querySelector('code');
    var copied = document.querySelector('script[data-copied]').getAttribute('data-copied');
    if (navigator.clipboard) navigator.clipboard.writeText(code.textContent);
    button.setAttribute('aria-label', copied);
    button.title = copied;
  });
});
