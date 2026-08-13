(() => {
  const nav = document.querySelector("#site-nav");
  const toggle = document.querySelector("[data-nav-toggle]");
  const toast = document.querySelector("[data-toast]");
  const year = document.querySelector("[data-year]");
  const printBtn = document.querySelector("[data-print]");
  const sections = [...document.querySelectorAll("main section[id]")];
  const navLinks = [...document.querySelectorAll(".site-nav a[href^='#']")];

  if (year) year.textContent = String(new Date().getFullYear());

  const closeNav = () => {
    nav?.classList.remove("is-open");
    toggle?.setAttribute("aria-expanded", "false");
  };

  toggle?.addEventListener("click", () => {
    const open = nav?.classList.toggle("is-open");
    toggle.setAttribute("aria-expanded", open ? "true" : "false");
  });

  nav?.addEventListener("click", (event) => {
    if (event.target instanceof HTMLAnchorElement) closeNav();
  });

  document.addEventListener("keydown", (event) => {
    if (event.key === "Escape") closeNav();
  });

  const showToast = (message) => {
    if (!toast) return;
    toast.textContent = message;
    toast.classList.add("is-on");
    window.clearTimeout(showToast.timer);
    showToast.timer = window.setTimeout(() => {
      toast.classList.remove("is-on");
    }, 2400);
  };

  document.querySelectorAll("[data-copy]").forEach((button) => {
    button.addEventListener("click", async () => {
      const value = button.getAttribute("data-copy") ?? "";
      try {
        await navigator.clipboard.writeText(value);
        button.classList.add("is-copied");
        button.textContent = "Copied";
        showToast("Email copied");
        window.setTimeout(() => {
          button.classList.remove("is-copied");
          button.textContent = "Copy";
        }, 2400);
      } catch {
        showToast("Copy failed — select the email instead");
      }
    });
  });

  printBtn?.addEventListener("click", () => window.print());

  const spy = () => {
    const fromTop = window.scrollY + 96;
    let current = sections[0]?.id;
    for (const section of sections) {
      if (section.offsetTop <= fromTop) current = section.id;
    }
    navLinks.forEach((link) => {
      const id = link.getAttribute("href")?.slice(1);
      link.classList.toggle("is-active", id === current);
    });
  };

  spy();
  window.addEventListener("scroll", spy, { passive: true });
})();
