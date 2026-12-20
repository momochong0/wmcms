// wmcms 后台交互脚本：删除确认与复制媒体地址（无第三方依赖）。
(function () {
  'use strict';

  // 带 data-confirm 的表单在提交前要求确认。
  document.addEventListener('submit', function (event) {
    var form = event.target;
    if (!form || !form.getAttribute) return;
    var message = form.getAttribute('data-confirm');
    if (message && !window.confirm(message)) {
      event.preventDefault();
    }
  });

  // 媒体库「复制地址」按钮：复制后短暂显示反馈文本。
  document.addEventListener('click', function (event) {
    var btn = event.target && event.target.closest ? event.target.closest('.js-copy') : null;
    if (!btn) return;
    var text = btn.getAttribute('data-copy') || '';
    if (!text) return;
    var original = btn.textContent;
    var done = function (ok) {
      btn.textContent = ok ? '已复制' : '复制失败';
      window.setTimeout(function () { btn.textContent = original; }, 1500);
    };
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(function () { done(true); }, function () { done(false); });
      return;
    }
    var input = document.createElement('input');
    input.value = text;
    document.body.appendChild(input);
    input.select();
    var ok = false;
    try { ok = document.execCommand('copy'); } catch (e) { ok = false; }
    document.body.removeChild(input);
    done(ok);
  });
})();
