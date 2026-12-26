(() => {
  const THEME_KEY = "nezha_docs_theme";
  const root = document.documentElement;
  const themeBtn = document.getElementById("theme-toggle");
  const menuBtn = document.getElementById("menu-toggle");
  const aside = document.getElementById("docs-aside");
  const mask = document.getElementById("docs-drawer-mask");
  const searchInput = document.getElementById("nav-search");
  const toast = document.getElementById("docs-toast");
  const toastText = document.getElementById("docs-toast-text");
  let toastTimer = null;

  function showToast(msg) {
    if (!toast || !toastText) return;
    toastText.textContent = msg;
    toast.classList.add("is-visible");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => {
      toast.classList.remove("is-visible");
    }, 2000);
  }

  function applyTheme(mode) {
    if (mode === "dark") {
      root.setAttribute("theme-mode", "dark");
      if (themeBtn) themeBtn.textContent = "浅色模式";
    } else {
      root.removeAttribute("theme-mode");
      if (themeBtn) themeBtn.textContent = "深色模式";
    }
  }

  const savedTheme = localStorage.getItem(THEME_KEY);
  if (savedTheme) {
    applyTheme(savedTheme);
  } else if (window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches) {
    applyTheme("dark");
  } else {
    applyTheme("light");
  }

  if (themeBtn) {
    themeBtn.addEventListener("click", () => {
      const next = root.getAttribute("theme-mode") === "dark" ? "light" : "dark";
      localStorage.setItem(THEME_KEY, next);
      applyTheme(next);
      showToast(next === "dark" ? "已切换为 TDesign 深色主题" : "已切换为 TDesign 浅色主题");
    });
  }

  function closeDrawer() {
    if (aside) aside.classList.remove("is-open");
    if (mask) mask.classList.remove("is-open");
  }

  if (menuBtn && aside && mask) {
    menuBtn.addEventListener("click", () => {
      aside.classList.toggle("is-open");
      mask.classList.toggle("is-open");
    });
    mask.addEventListener("click", closeDrawer);
  }

  document.querySelectorAll(".docs-nav-link").forEach((link) => {
    link.addEventListener("click", closeDrawer);
  });

  if (searchInput) {
    searchInput.addEventListener("input", () => {
      const q = searchInput.value.trim().toLowerCase();
      document.querySelectorAll(".docs-nav-group").forEach((group) => {
        let visibleCount = 0;
        group.querySelectorAll(".docs-nav-list li").forEach((item) => {
          const text = item.textContent.trim().toLowerCase();
          const matched = !q || text.includes(q);
          item.style.display = matched ? "" : "none";
          if (matched) visibleCount += 1;
        });
        group.style.display = visibleCount > 0 ? "" : "none";
      });
    });
  }

  document.querySelectorAll("[data-copy-btn]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      const block = btn.closest(".docs-codeblock");
      const code = block ? block.querySelector("pre code") : null;
      if (!code) return;
      try {
        await navigator.clipboard.writeText(code.textContent);
        const oldText = btn.textContent;
        btn.textContent = "已复制";
        showToast("命令/代码已复制到剪贴板");
        setTimeout(() => {
          btn.textContent = oldText;
        }, 1600);
      } catch {
        showToast("当前环境不支持自动复制，请手动选择复制");
      }
    });
  });

  document.querySelectorAll("[data-tab-group]").forEach((groupEl) => {
    const groupName = groupEl.getAttribute("data-tab-group");
    const buttons = groupEl.querySelectorAll(".t-tabs__nav-item");
    buttons.forEach((btn) => {
      btn.addEventListener("click", () => {
        const target = btn.getAttribute("data-tab-target");
        buttons.forEach((b) => b.classList.toggle("is-active", b === btn));
        if (groupName === "screenshots") {
          document.querySelectorAll(".docs-shot").forEach((card) => {
            const cat = card.getAttribute("data-category");
            card.classList.toggle("is-hidden", target !== "all" && cat !== target);
          });
        } else {
          document.querySelectorAll(`[data-tab-panel="${groupName}"]`).forEach((panel) => {
            panel.classList.toggle("is-active", panel.getAttribute("data-panel-id") === target);
          });
        }
      });
    });
  });

  const shots = Array.from(document.querySelectorAll(".docs-shot"));
  const backdrop = document.getElementById("lightbox-backdrop");
  const lbTitle = document.getElementById("lightbox-title");
  const lbImg = document.getElementById("lightbox-img");
  const lbDesc = document.getElementById("lightbox-desc");
  const lbCounter = document.getElementById("lightbox-counter");
  const lbPrev = document.getElementById("lightbox-prev");
  const lbNext = document.getElementById("lightbox-next");
  const lbClose = document.getElementById("lightbox-close");
  const lbOpenRaw = document.getElementById("lightbox-open-raw");
  let currentShotIdx = -1;

  function renderLightbox(index) {
    if (!shots.length || index < 0 || index >= shots.length) return;
    currentShotIdx = index;
    const card = shots[index];
    const src = card.getAttribute("data-src");
    const title = card.getAttribute("data-title");
    const desc = card.getAttribute("data-desc");
    if (lbTitle) lbTitle.textContent = title || "";
    if (lbImg) {
      lbImg.src = src || "";
      lbImg.alt = title || "";
    }
    if (lbDesc) lbDesc.textContent = desc || "";
    if (lbCounter) lbCounter.textContent = `${index + 1} / ${shots.length}`;
    if (lbOpenRaw) lbOpenRaw.href = src || "#";
    if (backdrop) backdrop.classList.add("is-open");
  }

  function closeLightbox() {
    if (backdrop) backdrop.classList.remove("is-open");
    currentShotIdx = -1;
  }

  shots.forEach((card, idx) => {
    card.addEventListener("click", () => renderLightbox(idx));
  });

  const heroPreview = document.getElementById("hero-preview");
  if (heroPreview && shots.length > 0) {
    heroPreview.addEventListener("click", () => renderLightbox(0));
  }

  if (lbPrev) {
    lbPrev.addEventListener("click", () => {
      if (currentShotIdx < 0) return;
      renderLightbox((currentShotIdx - 1 + shots.length) % shots.length);
    });
  }

  if (lbNext) {
    lbNext.addEventListener("click", () => {
      if (currentShotIdx < 0) return;
      renderLightbox((currentShotIdx + 1) % shots.length);
    });
  }

  if (lbClose) lbClose.addEventListener("click", closeLightbox);
  if (backdrop) {
    backdrop.addEventListener("click", (e) => {
      if (e.target === backdrop) closeLightbox();
    });
  }

  document.addEventListener("keydown", (e) => {
    if (!backdrop || !backdrop.classList.contains("is-open")) return;
    if (e.key === "Escape") closeLightbox();
    if (e.key === "ArrowLeft") renderLightbox((currentShotIdx - 1 + shots.length) % shots.length);
    if (e.key === "ArrowRight") renderLightbox((currentShotIdx + 1) % shots.length);
  });

  const sections = Array.from(document.querySelectorAll(".docs-section[id]"));
  const sideLinks = Array.from(document.querySelectorAll(".docs-nav-link[href^='#']"));
  const tocLinks = Array.from(document.querySelectorAll(".docs-toc__link[href^='#']"));

  function updateActiveNav() {
    let activeId = sections[0] ? sections[0].id : "";
    const scrollPos = window.scrollY + 120;
    for (const sec of sections) {
      if (sec.offsetTop <= scrollPos) {
        activeId = sec.id;
      }
    }
    sideLinks.forEach((el) => {
      el.classList.toggle("is-active", el.getAttribute("href") === `#${activeId}`);
    });
    tocLinks.forEach((el) => {
      el.classList.toggle("is-active", el.getAttribute("href") === `#${activeId}`);
    });
  }

  window.addEventListener("scroll", updateActiveNav, { passive: true });
  updateActiveNav();
})();
