const products = [
  {
    id: "lap-student-pro",
    name: "Student Performance Laptop",
    category: "laptops",
    useCase: "Students and families",
    price: 48990,
    icon: "💻",
    badge: "Setup ready",
    description: "Balanced notebook for classes, online exams, documents, and home use.",
    specs: ["16GB RAM", "512GB SSD", "Warranty", "Bag bundle"],
    services: ["OS setup", "Data migration", "Warranty reminder"],
  },
  {
    id: "cam-creator-kit",
    name: "Creator Mirrorless Kit",
    category: "cameras",
    useCase: "Creators and photographers",
    price: 82990,
    icon: "📷",
    badge: "Kit bundle",
    description: "Camera body, starter lens, memory, tripod, and cleaning essentials.",
    specs: ["4K video", "Lens check", "64GB card", "Tripod"],
    services: ["Buying consultation", "Firmware update", "Lens cleaning"],
  },
  {
    id: "pc-gaming-build",
    name: "Gaming PC Build",
    category: "pcs",
    useCase: "Gamers and PC builders",
    price: 118500,
    icon: "🖥️",
    badge: "Compatibility",
    description: "Custom build package with thermal planning, assembly, and burn-in report.",
    specs: ["RTX GPU", "1TB NVMe", "650W PSU", "Benchmarked"],
    services: ["Assembly", "BIOS setup", "Burn-in report"],
  },
  {
    id: "print-office-tank",
    name: "Office Ink Tank Printer",
    category: "printers",
    useCase: "Home and small office",
    price: 18990,
    icon: "🖨️",
    badge: "Installable",
    description: "Multifunction printer with driver setup, Wi-Fi configuration, and test print.",
    specs: ["Wi-Fi", "Scanner", "Low cost/page", "GST invoice"],
    services: ["Installation", "Driver setup", "AMC option"],
  },
  {
    id: "dock-business-usbc",
    name: "USB-C Work Desk Dock",
    category: "accessories",
    useCase: "Professionals and SMEs",
    price: 8990,
    icon: "🔌",
    badge: "Validated",
    description: "Desk dock for monitors, keyboard, mouse, charging, and network expansion.",
    specs: ["HDMI", "LAN", "PD charging", "Compatibility review"],
    services: ["Compatibility validation"],
  },
  {
    id: "ups-printer-pc",
    name: "Power Protection Bundle",
    category: "accessories",
    useCase: "Homes, clinics, and offices",
    price: 12990,
    icon: "🔋",
    badge: "Bundle",
    description: "UPS, surge protection, and cable kit sized for PC or printer workflows.",
    specs: ["UPS", "Surge guard", "Cables", "Load sizing"],
    services: ["Power sizing", "Onsite setup"],
  },
];

let activeCategory = "all";
const selected = new Map();

const productGrid = document.querySelector("#productGrid");
const resultCount = document.querySelector("#resultCount");
const resultTitle = document.querySelector("#resultTitle");
const searchInput = document.querySelector("#searchInput");
const budgetSelect = document.querySelector("#budgetSelect");
const serviceToggle = document.querySelector("#serviceToggle");
const cartCount = document.querySelector("#cartCount");
const cartTotal = document.querySelector("#cartTotal");
const categoryButtons = document.querySelectorAll(".category-card");

function formatPrice(value) {
  return new Intl.NumberFormat("en-IN", {
    style: "currency",
    currency: "INR",
    maximumFractionDigits: 0,
  }).format(value);
}

function matchesBudget(product) {
  const budget = budgetSelect.value;
  if (budget === "under50000") return product.price < 50000;
  if (budget === "50000to100000") return product.price >= 50000 && product.price <= 100000;
  if (budget === "above100000") return product.price > 100000;
  return true;
}

function matchesSearch(product) {
  const query = searchInput.value.trim().toLowerCase();
  if (!query) return true;
  const searchable = [
    product.name,
    product.category,
    product.useCase,
    product.description,
    ...product.specs,
    ...product.services,
  ]
    .join(" ")
    .toLowerCase();
  return searchable.includes(query);
}

function getFilteredProducts() {
  return products.filter((product) => {
    const categoryMatch = activeCategory === "all" || product.category === activeCategory;
    const serviceMatch = !serviceToggle.checked || product.services.length > 0;
    return categoryMatch && serviceMatch && matchesBudget(product) && matchesSearch(product);
  });
}

function renderProducts() {
  const filtered = getFilteredProducts();
  productGrid.innerHTML = filtered
    .map(
      (product) => `
        <article class="product-card">
          <div class="product-media" aria-hidden="true">
            <span class="badge">${product.badge}</span>
            <span>${product.icon}</span>
          </div>
          <div class="product-body">
            <span class="product-meta">${product.useCase}</span>
            <h3>${product.name}</h3>
            <p>${product.description}</p>
            <ul class="spec-list">
              ${product.specs.map((spec) => `<li>${spec}</li>`).join("")}
            </ul>
            <span class="service-chip">${product.services[0]}</span>
            <div class="product-foot">
              <span class="price">${formatPrice(product.price)}</span>
              <button class="add-button" type="button" data-id="${product.id}">Add</button>
            </div>
          </div>
        </article>
      `,
    )
    .join("");

  resultCount.textContent = `${filtered.length} item${filtered.length === 1 ? "" : "s"}`;
  const activeButton = document.querySelector(`.category-card[data-category="${activeCategory}"]`);
  resultTitle.textContent =
    activeCategory === "all" ? "Featured products" : activeButton?.querySelector("span")?.textContent || "Products";
}

function renderCart() {
  const items = [...selected.values()];
  const total = items.reduce((sum, product) => sum + product.price, 0);
  cartCount.textContent = `${items.length} item${items.length === 1 ? "" : "s"} selected`;
  cartTotal.textContent = formatPrice(total);
}

categoryButtons.forEach((button) => {
  button.addEventListener("click", () => {
    activeCategory = button.dataset.category;
    categoryButtons.forEach((item) => item.classList.toggle("active", item === button));
    renderProducts();
  });
});

[searchInput, budgetSelect, serviceToggle].forEach((control) => {
  control.addEventListener("input", renderProducts);
  control.addEventListener("change", renderProducts);
});

productGrid.addEventListener("click", (event) => {
  const button = event.target.closest(".add-button");
  if (!button) return;
  const product = products.find((item) => item.id === button.dataset.id);
  if (!product) return;
  if (selected.has(product.id)) {
    selected.delete(product.id);
    button.textContent = "Add";
  } else {
    selected.set(product.id, product);
    button.textContent = "Added";
  }
  renderCart();
});

renderProducts();
renderCart();
