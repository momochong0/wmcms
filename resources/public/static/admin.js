// wmcms 后台交互脚本：删除确认、复制媒体地址与仪表盘实时动态（WebSocket，无第三方依赖）。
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

  // 后台仪表盘实时动态面板：连接 /admin/ws 接收 article.*、user.*、notification.created 等事件。
  var feed = document.getElementById('realtime-feed');
  if (feed && 'WebSocket' in window) {
    var statusEl = document.getElementById('realtime-status');
    var wsPath = feed.getAttribute('data-ws') || '/admin/ws?topic=admin';
    var scheme = window.location.protocol === 'https:' ? 'wss://' : 'ws://';
    var retryTimer = null;
    var maxItems = 8;
    var labelMap = {
      'article.created': '文章创建',
      'article.updated': '文章更新',
      'article.published': '文章发布',
      'article.deleted': '文章删除',
      'user.created': '用户创建',
      'user.login': '用户登录',
      'settings.updated': '设置更新',
      'notification.created': '站内通知'
    };
    var connect = function () {
      if (statusEl) statusEl.textContent = '正在连接…';
      var ws;
      try {
        ws = new WebSocket(scheme + window.location.host + wsPath);
      } catch (e) {
        if (statusEl) statusEl.textContent = '连接失败';
        return;
      }
      ws.onopen = function () {
        if (statusEl) statusEl.textContent = '已连接';
      };
      ws.onmessage = function (event) {
        var msg;
        try { msg = JSON.parse(event.data); } catch (e) { return; }
        if (!msg || msg.type === 'connected') return;
        var data = msg.data || {};
        var item = document.createElement('div');
        item.className = 'realtime-item';
        var title = document.createElement('strong');
        title.textContent = labelMap[msg.type] || msg.type || '事件';
        item.appendChild(title);
        var detail = data.title || data.name || data.email || (data.keys ? '配置项：' + data.keys.join(', ') : '');
        if (detail) {
          var span = document.createElement('span');
          span.textContent = ' · ' + detail;
          item.appendChild(span);
        }
        var time = document.createElement('time');
        time.textContent = new Date().toLocaleTimeString('zh-CN', { hour12: false });
        item.appendChild(time);
        var placeholder = feed.querySelector('.empty');
        if (placeholder) placeholder.remove();
        feed.insertBefore(item, feed.firstChild);
        while (feed.children.length > maxItems) feed.removeChild(feed.lastChild);
      };
      ws.onclose = function () {
        if (statusEl) statusEl.textContent = '连接已断开，重连中…';
        if (retryTimer) window.clearTimeout(retryTimer);
        retryTimer = window.setTimeout(connect, 5000);
      };
      ws.onerror = function () {
        try { ws.close(); } catch (e) {}
      };
    };
    connect();
  }
})();
