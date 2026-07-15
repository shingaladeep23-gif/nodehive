import "@nodehive/ui/fonts";
import "./styles.css";

// Copy buttons on terminal blocks.
for (const btn of document.querySelectorAll<HTMLButtonElement>("[data-copy]")) {
  btn.addEventListener("click", async () => {
    const target = document.querySelector(btn.dataset.copy!);
    if (!target?.textContent) return;
    await navigator.clipboard.writeText(target.textContent.trim());
    const prev = btn.textContent;
    btn.textContent = "copied";
    setTimeout(() => (btn.textContent = prev), 1500);
  });
}

// Subtle scroll reveal (respects prefers-reduced-motion via CSS transition kill).
const io = new IntersectionObserver(
  (entries) => {
    for (const e of entries) {
      if (e.isIntersecting) {
        e.target.classList.add("revealed");
        io.unobserve(e.target);
      }
    }
  },
  { rootMargin: "0px 0px -8% 0px" },
);
for (const el of document.querySelectorAll("[data-reveal]")) io.observe(el);
