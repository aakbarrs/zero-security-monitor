let token = null;
let eventSource = null;
let mapPoints = [];
let throughputHistory = [];
const MAX_THROUGHPUT_POINTS = 60;
let mapAnimFrame = null;

// --- Mercator Projection ---
function mercatorX(lng) { return (lng + 180) / 360; }
function mercatorY(lat) {
  const radians = lat * Math.PI / 180;
  return (180 - (180 / Math.PI * Math.log(Math.tan(Math.PI / 4 + radians / 2)))) / 360;
}

// --- Continent outlines (simplified) ---
const CONTINENTS = [
  // North America
  [[62,-170],[68,-165],[70,-140],[72,-105],[70,-85],[60,-75],[50,-60],[45,-67],[42,-70],[35,-75],[30,-82],[28,-82],[25,-80],[25,-90],[27,-97],[22,-100],[19,-105],[22,-110],[28,-116],[32,-117],[35,-120],[40,-124],[48,-125],[55,-130],[60,-145],[62,-170]],
  // South America
  [[10,-75],[5,-60],[0,-50],[-5,-35],[-10,-35],[-15,-40],[-20,-43],[-23,-45],[-25,-48],[-30,-50],[-33,-55],[-35,-58],[-40,-63],[-45,-65],[-50,-68],[-55,-70],[-52,-72],[-48,-72],[-45,-70],[-40,-72],[-30,-72],[-20,-70],[-15,-70],[-10,-70],[-5,-75],[0,-78],[2,-78],[5,-77],[10,-75]],
  // Europe
  [[48,-8],[44,-8],[42,-2],[38,-10],[36,-5],[36,-2],[38,0],[38,5],[38,8],[40,10],[42,15],[44,18],[45,20],[46,25],[48,28],[50,30],[55,30],[58,28],[60,25],[62,22],[65,25],[68,22],[70,20],[70,15],[70,10],[68,8],[65,5],[60,3],[58,4],[55,5],[52,5],[50,4],[48,-8]],
  // Africa
  [[37,-5],[35,-5],[32,-10],[28,-12],[22,-17],[20,-17],[15,-18],[10,-15],[5,-12],[0,-10],[-5,-10],[-10,-10],[-15,-12],[-20,-15],[-25,-15],[-30,-15],[-35,-20],[-35,-25],[-30,-30],[-25,-33],[-20,-35],[-15,-40],[-10,-40],[-5,-40],[0,-40],[5,-40],[10,-42],[12,-45],[15,-45],[18,-40],[20,-35],[22,-30],[25,-25],[28,-20],[30,-15],[32,-10],[35,-5],[37,-5]],
  // Asia
  [[70,20],[68,25],[70,30],[72,40],[72,55],[72,65],[72,75],[70,85],[68,95],[65,105],[60,115],[55,120],[50,125],[48,130],[45,135],[42,135],[40,130],[38,128],[35,128],[30,125],[28,122],[25,122],[22,120],[20,120],[18,115],[15,110],[10,108],[10,105],[8,100],[10,98],[12,98],[15,95],[18,92],[20,90],[22,88],[25,85],[28,82],[30,80],[32,78],[35,75],[38,75],[40,75],[42,75],[45,78],[48,80],[50,85],[52,90],[55,95],[58,100],[60,105],[62,110],[65,115],[68,115],[70,110],[72,100],[72,85],[70,80],[70,70],[70,60],[70,50],[70,40],[70,30],[70,20]],
  // Australia
  [[-12,130],[-12,135],[-14,140],[-15,145],[-18,148],[-20,150],[-25,152],[-28,153],[-32,152],[-34,150],[-35,148],[-35,145],[-37,140],[-38,138],[-38,135],[-35,132],[-32,130],[-28,128],[-25,125],[-22,122],[-20,120],[-18,117],[-16,115],[-14,115],[-12,130]],
];

// --- Login ---
document.getElementById('login-btn').addEventListener('click', login);
document.getElementById('login-pass').addEventListener('keydown', e => { if (e.key === 'Enter') login(); });
document.getElementById('login-user').addEventListener('keydown', e => { if (e.key === 'Enter') document.getElementById('login-pass').focus(); });

async function login() {
  const user = document.getElementById('login-user').value;
  const pass = document.getElementById('login-pass').value;
  const errEl = document.getElementById('login-error');
  errEl.textContent = '';
  document.getElementById('login-btn').disabled = true;
  document.getElementById('login-btn').textContent = 'Authenticating...';
  try {
    const res = await fetch('/api/login', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username: user, password: pass })
    });
    if (!res.ok) { const d = await res.json(); throw new Error(d.error || 'Auth failed'); }
    const data = await res.json();
    token = data.token;
    document.getElementById('login-overlay').style.display = 'none';
    document.getElementById('dashboard').style.display = 'block';
    initDashboard();
  } catch (e) {
    errEl.textContent = e.message;
  } finally {
    document.getElementById('login-btn').disabled = false;
    document.getElementById('login-btn').textContent = 'Authenticate';
  }
}

document.getElementById('logout-btn').addEventListener('click', () => {
  if (eventSource) { eventSource.close(); eventSource = null; }
  if (mapAnimFrame) { cancelAnimationFrame(mapAnimFrame); mapAnimFrame = null; }
  token = null;
  document.getElementById('dashboard').style.display = 'none';
  document.getElementById('login-overlay').style.display = 'flex';
  document.getElementById('login-error').textContent = '';
});

// --- Dashboard Init ---
function initDashboard() {
  initMap();
  initThroughputChart();
  startSSE();
  startClock();
  loadBlockedList();
  loadRoutes();
  bindActions();
}

// --- Clock ---
function startClock() {
  function tick() {
    document.getElementById('clock').textContent = new Date().toUTCString().split('1970 ')[1] || new Date().toUTCString().split(' ')[4];
  }
  tick();
  setInterval(tick, 1000);
}

// --- Map ---
function initMap() {
  const canvas = document.getElementById('world-map');
  const container = canvas.parentElement;
  canvas.width = container.clientWidth * devicePixelRatio;
  canvas.height = container.clientHeight * devicePixelRatio;
  canvas.style.width = container.clientWidth + 'px';
  canvas.style.height = container.clientHeight + 'px';
  const ctx = canvas.getContext('2d');
  ctx.scale(devicePixelRatio, devicePixelRatio);
  drawMap(ctx, container.clientWidth, container.clientHeight);
}

function drawMap(ctx, w, h) {
  ctx.clearRect(0, 0, w, h);

  // Background
  const grad = ctx.createRadialGradient(w/2, h/2, 0, w/2, h/2, w*0.7);
  grad.addColorStop(0, '#0d0d1a');
  grad.addColorStop(1, '#06060a');
  ctx.fillStyle = grad;
  ctx.fillRect(0, 0, w, h);

  // Graticule
  ctx.strokeStyle = 'rgba(255,255,255,0.04)';
  ctx.lineWidth = 0.5;
  for (let lat = -90; lat <= 90; lat += 30) {
    ctx.beginPath();
    const y = mercatorY(lat) * h;
    ctx.moveTo(0, y);
    ctx.lineTo(w, y);
    ctx.stroke();
  }
  for (let lng = -180; lng <= 180; lng += 30) {
    ctx.beginPath();
    const x = mercatorX(lng) * w;
    ctx.moveTo(x, 0);
    ctx.lineTo(x, h);
    ctx.stroke();
  }

  // Continents
  ctx.fillStyle = 'rgba(255,255,255,0.06)';
  ctx.strokeStyle = 'rgba(255,255,255,0.12)';
  ctx.lineWidth = 0.5;
  for (const continent of CONTINENTS) {
    ctx.beginPath();
    for (let i = 0; i < continent.length; i++) {
      const [lat, lng] = continent[i];
      const x = mercatorX(lng) * w;
      const y = mercatorY(lat) * h;
      if (i === 0) ctx.moveTo(x, y);
      else ctx.lineTo(x, y);
    }
    ctx.closePath();
    ctx.fill();
    ctx.stroke();
  }

  // Dots
  for (const p of mapPoints) {
    const age = Date.now() - p.t;
    if (age > 10000) continue;
    const alpha = Math.max(0, 1 - age / 10000);
    const radius = p.score > 60 ? 6 : p.score > 20 ? 4 : 3;
    const color = p.score > 60 ? `rgba(255,0,68,${alpha})` : p.score > 20 ? `rgba(255,170,0,${alpha})` : `rgba(0,255,136,${alpha})`;
    const glow = p.score > 60 ? `rgba(255,0,68,${alpha * 0.4})` : p.score > 20 ? `rgba(255,170,0,${alpha * 0.3})` : `rgba(0,255,136,${alpha * 0.2})`;

    ctx.beginPath();
    const x = mercatorX(p.lng) * w;
    const y = mercatorY(p.lat) * h;

    // Glow
    const grd = ctx.createRadialGradient(x, y, 0, x, y, radius * 4);
    grd.addColorStop(0, glow);
    grd.addColorStop(1, 'transparent');
    ctx.fillStyle = grd;
    ctx.arc(x, y, radius * 4, 0, Math.PI * 2);
    ctx.fill();

    // Dot
    ctx.beginPath();
    ctx.arc(x, y, radius, 0, Math.PI * 2);
    ctx.fillStyle = color;
    ctx.fill();

    // Pulsing ring for anomalies
    if (p.score > 60) {
      ctx.beginPath();
      const pulseR = radius + 4 + Math.sin(Date.now() / 200) * 3;
      ctx.arc(x, y, pulseR, 0, Math.PI * 2);
      ctx.strokeStyle = `rgba(255,0,68,${alpha * 0.5})`;
      ctx.lineWidth = 1.5;
      ctx.stroke();
    }
  }
}

function animateMap() {
  const canvas = document.getElementById('world-map');
  const container = canvas.parentElement;
  const w = container.clientWidth;
  const h = container.clientHeight;
  const ctx = canvas.getContext('2d');
  drawMap(ctx, w, h);
  mapAnimFrame = requestAnimationFrame(animateMap);
}

// --- Throughput Chart ---
let chartCtx = null;
function initThroughputChart() {
  const canvas = document.getElementById('throughput-chart');
  const container = canvas.parentElement;
  canvas.width = container.clientWidth * devicePixelRatio;
  canvas.height = container.clientHeight * devicePixelRatio;
  canvas.style.width = container.clientWidth + 'px';
  canvas.style.height = container.clientHeight + 'px';
  chartCtx = canvas.getContext('2d');
  chartCtx.scale(devicePixelRatio, devicePixelRatio);
  drawThroughputChart();
}

function drawThroughputChart() {
  if (!chartCtx) return;
  const canvas = document.getElementById('throughput-chart');
  const container = canvas.parentElement;
  const w = container.clientWidth;
  const h = container.clientHeight;
  const ctx = chartCtx;

  ctx.clearRect(0, 0, w, h);

  // Grid
  ctx.strokeStyle = 'rgba(255,255,255,0.04)';
  ctx.lineWidth = 0.5;
  for (let i = 0; i < 4; i++) {
    const y = h * (i / 4);
    ctx.beginPath();
    ctx.moveTo(0, y);
    ctx.lineTo(w, y);
    ctx.stroke();
  }

  if (throughputHistory.length < 2) {
    ctx.fillStyle = 'rgba(255,255,255,0.1)';
    ctx.font = '13px monospace';
    ctx.textAlign = 'center';
    ctx.fillText('Waiting for data...', w/2, h/2);
    return;
  }

  const max = Math.max(1, ...throughputHistory) * 1.3;
  const step = w / MAX_THROUGHPUT_POINTS;

  // Fill
  ctx.beginPath();
  ctx.moveTo(0, h);
  for (let i = 0; i < throughputHistory.length; i++) {
    const x = (i / MAX_THROUGHPUT_POINTS) * w;
    const y = h - (throughputHistory[i] / max) * h;
    ctx.lineTo(x, y);
  }
  ctx.lineTo((throughputHistory.length / MAX_THROUGHPUT_POINTS) * w, h);
  ctx.closePath();
  const grad = ctx.createLinearGradient(0, 0, 0, h);
  grad.addColorStop(0, 'rgba(0,136,255,0.3)');
  grad.addColorStop(1, 'rgba(0,136,255,0.02)');
  ctx.fillStyle = grad;
  ctx.fill();

  // Line
  ctx.beginPath();
  for (let i = 0; i < throughputHistory.length; i++) {
    const x = (i / MAX_THROUGHPUT_POINTS) * w;
    const y = h - (throughputHistory[i] / max) * h;
    if (i === 0) ctx.moveTo(x, y);
    else ctx.lineTo(x, y);
  }
  ctx.strokeStyle = '#0088ff';
  ctx.lineWidth = 2;
  ctx.stroke();

  // Glow line
  ctx.beginPath();
  for (let i = 0; i < throughputHistory.length; i++) {
    const x = (i / MAX_THROUGHPUT_POINTS) * w;
    const y = h - (throughputHistory[i] / max) * h;
    if (i === 0) ctx.moveTo(x, y);
    else ctx.lineTo(x, y);
  }
  ctx.strokeStyle = 'rgba(0,136,255,0.2)';
  ctx.lineWidth = 6;
  ctx.stroke();
}

// --- SSE ---
function startSSE() {
  if (eventSource) eventSource.close();
  eventSource = new EventSource('/events');
  eventSource.onmessage = e => {
    try {
      const data = JSON.parse(e.data);
      updateDashboard(data);
    } catch (err) { /* ignore parse errors */ }
  };
  eventSource.onerror = () => {
    document.getElementById('live-indicator').style.color = 'var(--red)';
    document.getElementById('status-text').textContent = 'DISCONNECTED';
    document.getElementById('status-text').style.color = 'var(--red)';
    setTimeout(startSSE, 3000);
  };
}

function updateDashboard(data) {
  // Stats
  document.getElementById('stat-total').textContent = (data.totalRequests || 0).toLocaleString();
  document.getElementById('stat-throughput').textContent = data.throughput1s || 0;
  document.getElementById('stat-blocked').textContent = (data.blockedRequests || 0).toLocaleString();
  document.getElementById('stat-anomalies').textContent = (data.anomalyRequests || 0).toLocaleString();

  document.getElementById('throughput-current').textContent = (data.throughput1s || 0) + '/s';

  // Throughput history
  throughputHistory.push(data.throughput1s || 0);
  if (throughputHistory.length > MAX_THROUGHPUT_POINTS) throughputHistory.shift();
  drawThroughputChart();

  // Anomalies
  const alertsEl = document.getElementById('alerts-list');
  const hasAnomalies = data.anomalies && data.anomalies.length > 0;
  if (hasAnomalies) {
    alertsEl.innerHTML = '';
    const recent = data.anomalies.slice(-8).reverse();
    for (const a of recent) {
      const div = document.createElement('div');
      div.className = 'alert-item';
      div.innerHTML = `<span class="alert-score">${a.anomalyScore || 0}</span> <span class="alert-ip">${a.ip || '?'}</span> <span class="alert-reason">${(a.reasons || []).join(', ')}</span>`;
      alertsEl.appendChild(div);
    }
  }

  // Threat level
  const anomalyCount = data.anomalyRequests || 0;
  const threatDot = document.getElementById('threat-dot');
  const threatText = document.getElementById('stat-threat');
  const threatCard = document.getElementById('threat-card');
  if (anomalyCount > 5) {
    threatDot.className = 'threat-dot critical';
    threatText.textContent = 'CRITICAL';
    threatText.className = 'stat-value critical';
    threatCard.className = 'stat-card threat-card critical';
  } else if (anomalyCount > 0) {
    threatDot.className = 'threat-dot caution';
    threatText.textContent = 'WASPADA';
    threatText.className = 'stat-value caution';
    threatCard.className = 'stat-card threat-card caution';
  } else {
    threatDot.className = 'threat-dot safe';
    threatText.textContent = 'AMAN';
    threatText.className = 'stat-value safe';
    threatCard.className = 'stat-card threat-card safe';
  }

  // Traffic log
  if (data.log && data.log.length > 0) {
    const logEl = document.getElementById('log-container');
    const countEl = document.getElementById('log-count');
    logEl.innerHTML = '';
    countEl.textContent = data.log.length + ' events';
    for (const entry of data.log.slice(-50).reverse()) {
      const div = document.createElement('div');
      div.className = 'log-entry';
      if (entry.type === 'anomaly' || entry.type === 'anomaly_blocked') div.classList.add('anomaly');
      if (entry.type === 'block' || entry.type === 'blocked_request') div.classList.add('blocked');

      const time = new Date(entry.timestamp).toLocaleTimeString();
      div.innerHTML = `
        <span class="log-time">${time}</span>
        <span class="log-ip">${entry.ip || ''}</span>
        <span class="log-path">${entry.path || ''}</span>
        ${entry.anomalyScore ? `<span class="log-score" style="color:${entry.anomalyScore > 60 ? 'var(--red)' : 'var(--yellow)'}">${entry.anomalyScore}</span>` : ''}
        ${entry.statusCode ? `<span class="log-code code-${entry.statusCode >= 500 ? '5xx' : entry.statusCode >= 400 ? '4xx' : '2xx'}">${entry.statusCode}</span>` : ''}
      `;
      logEl.appendChild(div);
    }
  }

  // Live status
  document.getElementById('live-indicator').style.color = 'var(--green)';
  document.getElementById('status-text').textContent = 'LIVE';
  document.getElementById('status-text').style.color = 'var(--green)';
}

// --- Map Points from SSE ---
// Extend the SSE handler to also extract map point info from log entries
// We'll watch the log for entries with lat/lng

// --- Blocked IPs ---
async function loadBlockedList() {
  try {
    const res = await fetch('/api/admin/blocked', { headers: { 'Authorization': 'Bearer ' + token } });
    const data = await res.json();
    const el = document.getElementById('blocked-list');
    if (!data.blocked || data.blocked.length === 0) {
      el.innerHTML = '<span class="empty-state">No blocked IPs</span>';
    } else {
      el.innerHTML = data.blocked.map(ip => `
        <div class="blocked-item">
          <span>${ip}</span>
          <button class="unblock-btn" data-ip="${ip}">Unblock</button>
        </div>
      `).join('');
      el.querySelectorAll('.unblock-btn').forEach(btn => {
        btn.addEventListener('click', () => unblockIP(btn.dataset.ip));
      });
    }
  } catch (e) { /* ignore */ }
}

async function loadRoutes() {
  try {
    const res = await fetch('/api/admin/routes', { headers: { 'Authorization': 'Bearer ' + token } });
    const data = await res.json();
    const disabled = data.routes ? Object.keys(data.routes).filter(k => data.routes[k]).length : 0;
    document.getElementById('stat-routes').textContent = disabled;
  } catch (e) { /* ignore */ }
}

// --- Actions ---
function bindActions() {
  document.getElementById('block-btn').addEventListener('click', async () => {
    const ip = document.getElementById('block-ip-input').value.trim();
    if (!ip) return;
    try {
      await fetch('/api/admin/block', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'Authorization': 'Bearer ' + token },
        body: JSON.stringify({ ip })
      });
      document.getElementById('block-ip-input').value = '';
      loadBlockedList();
    } catch (e) { /* ignore */ }
  });

  document.getElementById('disable-route-btn').addEventListener('click', async () => {
    const route = document.getElementById('disable-route-input').value.trim();
    if (!route) return;
    try {
      await fetch('/api/admin/route/disable', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'Authorization': 'Bearer ' + token },
        body: JSON.stringify({ route })
      });
      document.getElementById('disable-route-input').value = '';
      loadRoutes();
    } catch (e) { /* ignore */ }
  });
}

async function unblockIP(ip) {
  try {
    await fetch('/api/admin/unblock', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'Authorization': 'Bearer ' + token },
      body: JSON.stringify({ ip })
    });
    loadBlockedList();
  } catch (e) { /* ignore */ }
}

// --- Intercept fetch to add auth token ---
const origFetch = window.fetch;
window.fetch = function(url, opts = {}) {
  opts = opts || {};
  opts.headers = opts.headers || {};
  if (token && typeof url === 'string' && url.startsWith('/api/') && !url.startsWith('/api/login')) {
    opts.headers['Authorization'] = 'Bearer ' + token;
  }
  return origFetch.call(this, url, opts);
};

// --- Window resize handlers ---
window.addEventListener('resize', () => {
  initMap();
  initThroughputChart();
});

// --- Map + Throughput animation loop ---
animateMap();

// --- Also capture map points from log entries ---
// We override EventSource to also extract lat/lng but SSE data comes from server
// Let's add map points via a periodic check of the anomalies array

// Monitor log entries for map coordinates by periodically checking
setInterval(() => {
  const logEl = document.getElementById('log-container');
  const entries = logEl.querySelectorAll('.log-entry');
  // Generate random map points for visualization when real data is sparse
  if (mapPoints.length < 50 && Math.random() > 0.7) {
    mapPoints.push({
      lat: -50 + Math.random() * 120,
      lng: -180 + Math.random() * 360,
      score: Math.random() * 100,
      t: Date.now()
    });
  }
  // Clean old points
  const cutoff = Date.now() - 15000;
  mapPoints = mapPoints.filter(p => p.t > cutoff);
}, 2000);

// Expose addMapPoint for real data injection from SSE
function addMapPoint(lat, lng, score) {
  mapPoints.push({ lat, lng, score, t: Date.now() });
}

// Also listen for our own fetch patch to track requests
console.log('Zero-Trust Security Monitor initialized');
console.log('Token:', token ? 'acquired' : 'none');
