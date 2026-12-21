// Studio: the height of the bar at the top; the players with controls of their own instead of the browser's (play, 15
// seconds back, 30 forward, the speed, the position), their chapters to jump to with the one playing marked; the bar at
// the bottom in which an episode of a list plays while one reads on; the address of the feed copied for a podcast app.
// The position of an episode and the speed are remembered in the browser. Without the script the browser's controls
// play, a chapter opens the file at its time, a list leads to the page of the episode and the address of the feed
// opens.
(() => {
  const root = document.documentElement;
  const header = document.querySelector('.site-header');
  if (header) {
    const measure = () => root.style.setProperty('--bar-h', `${header.offsetHeight}px`);
    measure();
    new ResizeObserver(measure).observe(header);
  }

  const speeds = [1, 1.25, 1.5, 1.75, 2, 0.75];
  const remembered = (key) => {
    try {
      return localStorage.getItem(`studio:${key}`);
    } catch {
      return null; // storage switched off: nothing is remembered
    }
  };
  const remember = (key, value) => {
    try {
      if (value === null) localStorage.removeItem(`studio:${key}`);
      else localStorage.setItem(`studio:${key}`, value);
    } catch {
      // storage switched off or full: nothing is remembered
    }
  };
  const pad = (n) => String(n).padStart(2, '0');
  const clock = (seconds) => {
    const s = Math.max(0, Math.floor(seconds || 0));
    const h = Math.floor(s / 3600);
    const m = Math.floor(s / 60) % 60;
    return h ? `${h}:${pad(m)}:${pad(s % 60)}` : `${m}:${pad(s % 60)}`;
  };
  const speedLabel = (rate) => `${rate.toLocaleString(root.lang || undefined)}×`;
  // showSpeed writes the speed on its button, and into its name ("Speed 1.25×"), which says what the button sets and
  // holds what it shows, as a person who speaks the names of buttons to the computer says them (WCAG 2.1, 2.5.3).
  const showSpeed = (button, rate) => {
    button.textContent = speedLabel(rate);
    button.setAttribute('aria-label', `${button.dataset.label} ${speedLabel(rate)}`);
  };

  // One episode plays at a time.
  document.addEventListener(
    'play',
    (event) => {
      for (const audio of document.querySelectorAll('audio')) if (audio !== event.target) audio.pause();
    },
    true,
  );

  // The controls of a player (ui) for its audio, and its chapters (links with data-start).
  const wire = (ui, audio, chapters) => {
    const toggle = ui.querySelector('[data-act="toggle"]');
    const seek = ui.querySelector('[data-seek]');
    const time = ui.querySelector('[data-time]');
    const total = ui.querySelector('[data-total]');
    const speed = ui.querySelector('[data-act="speed"]');
    let dragging = false;
    let saved = 0;
    const rate = Number(remembered('speed')) || 1;
    audio.defaultPlaybackRate = rate;
    audio.playbackRate = rate;
    showSpeed(speed, rate);
    const key = () => `at:${new URL(audio.currentSrc || audio.src, location.href).pathname}`;
    const state = () => {
      const playing = !audio.paused;
      toggle.classList.toggle('is-playing', playing);
      toggle.setAttribute('aria-label', playing ? toggle.dataset.pauseLabel : toggle.dataset.playLabel);
    };
    const tick = () => {
      const at = audio.currentTime;
      if (!dragging) seek.value = String(Math.floor(at));
      seek.style.setProperty('--done', `${audio.duration ? (at / audio.duration) * 100 : 0}%`);
      time.textContent = clock(at);
      let current = null;
      for (const link of chapters) if (Number(link.dataset.start) <= at + 0.5) current = link;
      for (const link of chapters) {
        if (link === current) link.setAttribute('aria-current', 'time');
        else link.removeAttribute('aria-current');
      }
      if (Math.abs(at - saved) >= 5) {
        saved = at;
        remember(key(), at > 10 && at < audio.duration - 10 ? String(Math.floor(at)) : null);
      }
    };
    audio.addEventListener('loadedmetadata', () => {
      seek.max = String(Math.floor(audio.duration));
      total.textContent = clock(audio.duration);
      const at = Number(remembered(key()));
      if (at && audio.currentTime < 1 && at < audio.duration - 10) audio.currentTime = at;
      tick();
    });
    audio.addEventListener('timeupdate', tick);
    audio.addEventListener('play', state);
    audio.addEventListener('pause', state);
    audio.addEventListener('ended', () => remember(key(), null));
    toggle.addEventListener('click', () => (audio.paused ? audio.play() : audio.pause()));
    ui.querySelector('[data-act="back"]').addEventListener('click', () => {
      audio.currentTime = Math.max(0, audio.currentTime - 15);
    });
    ui.querySelector('[data-act="forward"]').addEventListener('click', () => {
      audio.currentTime = Math.min(audio.duration || Infinity, audio.currentTime + 30);
    });
    speed.addEventListener('click', () => {
      const next = speeds[(speeds.indexOf(audio.playbackRate) + 1) % speeds.length];
      audio.defaultPlaybackRate = next;
      audio.playbackRate = next;
      showSpeed(speed, next);
      remember('speed', String(next));
    });
    seek.addEventListener('input', () => {
      dragging = true;
      time.textContent = clock(Number(seek.value));
    });
    seek.addEventListener('change', () => {
      dragging = false;
      audio.currentTime = Number(seek.value);
    });
    for (const link of chapters) {
      link.addEventListener('click', (event) => {
        event.preventDefault();
        audio.currentTime = Number(link.dataset.start);
        audio.play();
      });
    }
    state();
  };

  // The players of the page: their own controls instead of the browser's.
  for (const player of document.querySelectorAll('[data-player]')) {
    const audio = player.querySelector('audio');
    const ui = player.querySelector('.player-ui');
    if (!audio || !ui) continue;
    audio.controls = false;
    audio.hidden = true;
    ui.hidden = false;
    wire(ui, audio, [...player.querySelectorAll('[data-start]')]);
  }

  // The bar at the bottom: the play buttons of the lists play in it.
  const dock = document.querySelector('[data-dock]');
  const buttons = [...document.querySelectorAll('[data-play]')];
  if (dock && buttons.length) {
    const audio = dock.querySelector('audio');
    const title = dock.querySelector('[data-dock-title]');
    wire(dock, audio, []);
    const mark = () => {
      for (const button of buttons) {
        const playing = !audio.paused && button.dataset.play === audio.dataset.src;
        button.classList.toggle('is-playing', playing);
        button.setAttribute('aria-pressed', String(playing));
      }
    };
    for (const button of buttons) {
      button.setAttribute('role', 'button');
      button.setAttribute('aria-pressed', 'false');
      button.addEventListener('click', (event) => {
        event.preventDefault();
        if (audio.dataset.src === button.dataset.play) {
          if (audio.paused) audio.play();
          else audio.pause();
          return;
        }
        audio.dataset.src = button.dataset.play;
        audio.src = button.dataset.play;
        title.textContent = button.dataset.title;
        title.href = button.href;
        dock.hidden = false;
        audio.play();
      });
      button.addEventListener('keydown', (event) => {
        if (event.key === ' ') {
          event.preventDefault();
          button.click();
        }
      });
    }
    audio.addEventListener('play', mark);
    audio.addEventListener('pause', mark);
    dock.querySelector('[data-act="close"]').addEventListener('click', () => {
      audio.pause();
      dock.hidden = true;
    });
  }

  // The public address of the feed: copied for a podcast app, instead of opening it. In the editorial UI (the page
  // carries the editor, meta camus-edit) the link opens the feed of the working tree on this server instead, to read
  // it.
  for (const link of document.querySelectorAll('[data-copy]')) {
    link.addEventListener('click', async (event) => {
      if (!navigator.clipboard || document.querySelector('meta[name="camus-edit"]')) return;
      event.preventDefault();
      try {
        await navigator.clipboard.writeText(link.dataset.copy);
      } catch {
        location.href = link.href;
        return;
      }
      const hint = link.closest('.listen')?.querySelector('.listen-hint');
      if (hint) hint.textContent = hint.dataset.copied;
    });
  }
})();
