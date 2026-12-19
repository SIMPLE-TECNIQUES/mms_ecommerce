import { HttpClient, HttpErrorResponse, HttpHeaders } from '@angular/common/http';
import { ApplicationRef, Injectable, TransferState, computed, inject, signal } from '@angular/core';
import { catchError, concatMap, defer, finalize, from, of, switchMap, tap, throwError, timeout } from 'rxjs';
import { API_BASE_URL } from './api-config';
import { IS_BROWSER, browserLocal } from './platform';
import { AuthService, AuthUser } from './auth.service';
import { CheckoutDetails } from './checkout-details';

export type Category = 'laptops' | 'cameras' | 'pcs' | 'printers' | 'accessories' | 'phones';

export interface ProductCatalog {
  icecatId?: number;
  sourceUrl?: string;
  brand: string;
  partCode: string;
  modelCode?: string;
  gtins: string[];
}

export type ProductLookup = { gtin: string } | { brand: string; partCode: string };

export interface ProductCatalogDraft {
  catalog: ProductCatalog;
  name: string;
  useCase: string;
  description: string;
  specs: string[];
  imageUrl: string;
}

export interface Product {
  catalog?: ProductCatalog;
  id: string;
  name: string;
  category: Category;
  useCase: string;
  price: number;
  stock: number;
  stockVersion?: number;
  icon: string;
  badge: string;
  description: string;
  specs: string[];
  services: string[];
  /** Product photo URL (https://… or a site path). Empty means the CSS icon is shown. */
  imageUrl?: string;
}

export interface ProductInput {
  catalog?: ProductCatalog;
  id: string;
  name: string;
  category: Category;
  useCase: string;
  price: number;
  stock: number;
  stockVersion?: number;
  icon: string;
  badge: string;
  description: string;
  specs: string[];
  services: string[];
  imageUrl: string;
}

export interface CategoryOption {
  id: Category;
  label: string;
  description: string;
}

export interface ServiceGroup {
  title: string;
  category: Category;
  summary: string;
  services: {
    title: string;
    summary: string;
    turnaround: string;
  }[];
}

export interface CartItem {
  productId: string;
  productName: string;
  quantity: number;
  unitPrice: number;
  lineTotal: number;
}

export interface BackendCart {
  id: number;
  sessionId?: string;
  status: string;
  items: CartItem[];
  totalAmount: number;
}

export interface OrderPayload {
  customerName: string;
  customerEmail: string;
  paymentMethod: string;
  checkoutDetails: CheckoutDetails;
  expectedTotal: number;
  items: {
    productId: string;
    quantity: number;
  }[];
}

export interface OrderResult {
  id: number;
  customerName: string;
  customerEmail: string;
  checkoutDetails?: CheckoutDetails;
  status: string;
  paymentMethod: string;
  paymentStatus: string;
  paymentProvider: string;
  paymentReference: string;
  transactionId: string;
  settlementNotes: string;
  fulfillmentStatus: string;
  inventoryReserved: boolean;
  invoiceNumber: string;
  trackingId: string;
  serialNumbers: string;
  assignedStaff: string;
  fulfillmentNotes: string;
  totalAmount: number;
  /** Total of processed gateway refunds, in rupees. */
  refundedAmount?: number;
  gatewayOrderId?: string;
  reservationExpiresAt?: string | null;
  createdAt?: string;
  /** Present when the order needs online payment (Razorpay Checkout). */
  payment?: PaymentStart;
  items?: {
    productId: string;
    productName: string;
    quantity: number;
    unitPrice: number;
    lineTotal: number;
  }[];
}

export interface MonthlyInventory {
  recordedSince: string | null;
  stock: {
    productId: string;
    productName: string;
    category: string;
    unitPrice: number;
    available: number;
  }[];
  sales: {
    id: number;
    orderId: number;
    orderedAt: string;
    invoiceNumber: string;
    productId: string;
    productName: string;
    quantity: number;
    unitPrice: number;
    paymentStatus: string;
    fulfillmentStatus: string;
  }[];
}

export type RefundStatus = 'requested' | 'pending' | 'processed' | 'failed';

export interface RefundRecord {
  id: number;
  orderId: number;
  provider: string;
  paymentId: string;
  gatewayRefundId: string;
  /** Rupees. */
  amount: number;
  status: RefundStatus;
  reason: string;
  requestedBy: string;
  failureReason: string;
  createdAt: string;
  updatedAt: string;
}

export interface RefundPayload {
  /** Whole rupees; 0 refunds everything not yet refunded. */
  amount: number;
  reason: string;
}

export interface RefundResponse {
  order?: OrderResult;
  refund: RefundRecord;
  /** Set when Razorpay's answer is not known yet (HTTP 202). */
  message?: string;
}

export interface PaymentStart {
  provider: 'razorpay';
  keyId: string;
  gatewayOrderId: string;
  /** Amount in paise. */
  amount: number;
  currency: string;
  name: string;
  testMode: boolean;
}

export interface PaymentConfig {
  razorpay: { enabled: boolean; keyId?: string; testMode?: boolean };
  payOnDelivery?: boolean;
}

export interface RazorpayVerifyPayload {
  orderId: number;
  razorpayOrderId: string;
  razorpayPaymentId: string;
  razorpaySignature: string;
}

export interface FulfillmentDetailsPayload {
  invoiceNumber: string;
  trackingId: string;
  serialNumbers: string;
  assignedStaff: string;
  fulfillmentNotes: string;
}

export interface PaymentDetailsPayload {
  paymentProvider: string;
  paymentReference: string;
  transactionId: string;
  settlementNotes: string;
}

export interface ServiceRequestPayload {
  customerName: string;
  customerEmail: string;
  productId?: string;
  categoryId?: string;
  issueSummary: string;
}

export type UserRole = 'customer' | 'staff' | 'admin';

export interface AdminUser extends AuthUser {
  checkoutProfile?: CheckoutDetails;
  id: number;
  role: UserRole;
}

export interface ServiceRequestResult {
  id: number;
  customerName: string;
  customerEmail: string;
  productId?: string;
  categoryId?: string;
  issueSummary: string;
  status: string;
  createdAt?: string;
}

const CART_ID_KEY = 'mms-cart-id';
const SESSION_ID_KEY = 'mms-session-id';


const FALLBACK_CATEGORIES: CategoryOption[] = [
  { id: 'cameras', label: 'Camera', description: 'Creator kits, CCTV, lenses' },
  { id: 'laptops', label: 'Laptop', description: 'Student, business, gaming' },
  { id: 'pcs', label: 'PC', description: 'Custom builds and workstations' },
  { id: 'printers', label: 'Printer', description: 'Home, office, consumables' },
  { id: 'accessories', label: 'Accessories', description: 'Docks, UPS, power, cables' },
  { id: 'phones', label: 'Smartphones', description: 'Mobile phones and smartphones' },
];

const FALLBACK_PRODUCTS: Product[] = [
  {
    id: 'lap-student-pro',
    name: 'Student Performance Laptop',
    category: 'laptops',
    useCase: 'Students and families',
    price: 48990,
    stock: 8,
    icon: 'laptop',
    badge: 'Setup ready',
    description: 'Balanced notebook for classes, online exams, documents, and home use.',
    specs: ['16GB RAM', '512GB SSD', 'Warranty', 'Bag bundle'],
    services: ['OS setup', 'Data migration', 'Warranty reminder'],
  },
  {
    id: 'cam-creator-kit',
    name: 'Creator Mirrorless Kit',
    category: 'cameras',
    useCase: 'Creators and photographers',
    price: 82990,
    stock: 5,
    icon: 'camera',
    badge: 'Kit bundle',
    description: 'Camera body, starter lens, memory, tripod, and cleaning essentials.',
    specs: ['4K video', 'Lens check', '64GB card', 'Tripod'],
    services: ['Buying consultation', 'Firmware update', 'Lens cleaning'],
  },
  {
    id: 'pc-gaming-build',
    name: 'Gaming PC Build',
    category: 'pcs',
    useCase: 'Gamers and PC builders',
    price: 118500,
    stock: 3,
    icon: 'desktop',
    badge: 'Compatibility',
    description: 'Custom build package with thermal planning, assembly, and burn-in report.',
    specs: ['RTX GPU', '1TB NVMe', '650W PSU', 'Benchmarked'],
    services: ['Assembly', 'BIOS setup', 'Burn-in report'],
  },
  {
    id: 'print-office-tank',
    name: 'Office Ink Tank Printer',
    category: 'printers',
    useCase: 'Home and small office',
    price: 18990,
    stock: 10,
    icon: 'printer',
    badge: 'Installable',
    description: 'Multifunction printer with driver setup, Wi-Fi configuration, and test print.',
    specs: ['Wi-Fi', 'Scanner', 'Low cost/page', 'GST invoice'],
    services: ['Installation', 'Driver setup', 'AMC option'],
  },
  {
    id: 'dock-business-usbc',
    name: 'USB-C Work Desk Dock',
    category: 'accessories',
    useCase: 'Professionals and SMEs',
    price: 8990,
    stock: 14,
    icon: 'plug',
    badge: 'Validated',
    description: 'Desk dock for monitors, keyboard, mouse, charging, and network expansion.',
    specs: ['HDMI', 'LAN', 'PD charging', 'Compatibility review'],
    services: ['Compatibility validation'],
  },
  {
    id: 'ups-printer-pc',
    name: 'Power Protection Bundle',
    category: 'accessories',
    useCase: 'Homes, clinics, and offices',
    price: 12990,
    stock: 6,
    icon: 'battery',
    badge: 'Bundle',
    description: 'UPS, surge protection, and cable kit sized for PC or printer workflows.',
    specs: ['UPS', 'Surge guard', 'Cables', 'Load sizing'],
    services: ['Power sizing', 'Onsite setup'],
  },
];

@Injectable({ providedIn: 'root' })
export class CommerceState {
  private readonly http = inject(HttpClient);
  private readonly api = inject(API_BASE_URL);
  private readonly auth = inject(AuthService);

  readonly categories = signal<CategoryOption[]>(FALLBACK_CATEGORIES);
  /**
   * In the browser the offline demo catalogue shows until the API answers. Prerendered pages
   * never contain demo products: they show the live catalogue, or none if the API was down.
   */
  readonly products = signal<Product[]>(IS_BROWSER ? FALLBACK_PRODUCTS : []);

  readonly serviceGroups: ServiceGroup[] = [
    {
      title: 'Laptop Services',
      category: 'laptops',
      summary: 'Repairs, upgrades, setup and performance care for student, business and gaming laptops.',
      services: [
        {
          title: 'Diagnosis and health check',
          summary: 'Hardware, battery, display, keyboard, storage, software and boot inspection.',
          turnaround: '30-60 min',
        },
        {
          title: 'SSD, RAM and data migration',
          summary: 'Speed upgrade with OS readiness, file migration and basic app setup.',
          turnaround: '1-2 hrs',
        },
        {
          title: 'Screen, keyboard and battery replacement',
          summary: 'Replacement support for cracked screens, faulty keyboards and degraded batteries.',
          turnaround: '1-2 days',
        },
        {
          title: 'Cleaning, overheating and thermal paste',
          summary: 'Fan cleaning, airflow check and thermal service for heating or shutdown issues.',
          turnaround: '1-2 hrs',
        },
        {
          title: 'OS, drivers and virus cleanup',
          summary: 'Windows setup, driver install, security cleanup, recovery and slow-system fixes.',
          turnaround: 'Same day',
        },
      ],
    },
    {
      title: 'Printer Services',
      category: 'printers',
      summary: 'Setup, print-quality repair and maintenance for home, office and ink-tank printers.',
      services: [
        {
          title: 'Printer installation and Wi-Fi setup',
          summary: 'Driver install, wireless setup, scanner setup and test print verification.',
          turnaround: '30-60 min',
        },
        {
          title: 'Print quality correction',
          summary: 'Fix lines, faded output, paper smudges, blocked nozzles and alignment issues.',
          turnaround: '1-2 hrs',
        },
        {
          title: 'Paper jam and feed repair',
          summary: 'Roller, tray, pickup and paper-path checks for recurring paper jams.',
          turnaround: 'Same day',
        },
        {
          title: 'Ink, toner and maintenance kit support',
          summary: 'Consumable replacement, fuser/roller maintenance guidance and usage checks.',
          turnaround: 'Same day',
        },
      ],
    },
    {
      title: 'Camera Services',
      category: 'cameras',
      summary: 'Creator-kit setup, cleaning and configuration support for cameras and accessories.',
      services: [
        {
          title: 'Camera setup and demo',
          summary: 'Initial setup, memory card check, shooting modes and basic handling guidance.',
          turnaround: '30-60 min',
        },
        {
          title: 'Firmware and lens check',
          summary: 'Firmware readiness, lens compatibility and starter image-quality review.',
          turnaround: 'Same day',
        },
        {
          title: 'Sensor, lens and body cleaning',
          summary: 'Safe external cleaning and service-center routing for advanced cleaning needs.',
          turnaround: 'Same day',
        },
      ],
    },
    {
      title: 'Desktop PC Services',
      category: 'pcs',
      summary: 'Build, upgrade, repair and maintenance support for custom desktops and workstations.',
      services: [
        {
          title: 'Custom PC assembly',
          summary: 'Compatibility check, assembly, BIOS setup, cable management and burn-in test.',
          turnaround: '1-2 days',
        },
        {
          title: 'Performance upgrade',
          summary: 'Storage, memory, GPU, cooling and power-supply upgrade planning.',
          turnaround: 'Same day',
        },
        {
          title: 'Troubleshooting and OS recovery',
          summary: 'No-display, boot failure, blue screen, malware and slow-performance fixes.',
          turnaround: 'Same day',
        },
      ],
    },
    {
      title: 'Accessories and Power Services',
      category: 'accessories',
      summary: 'Compatibility, installation and power-protection support for add-ons and office setups.',
      services: [
        {
          title: 'Dock and accessory compatibility',
          summary: 'Compatibility check for USB-C docks, monitors, chargers, adapters and cables.',
          turnaround: '30-60 min',
        },
        {
          title: 'UPS and power sizing',
          summary: 'Load calculation, backup-time guidance, surge protection and setup support.',
          turnaround: 'Same day',
        },
        {
          title: 'Warranty and service-plan support',
          summary: 'Invoice, warranty reminder, claim guidance and authorized service routing.',
          turnaround: 'Same day',
        },
      ],
    },
  ];

  readonly selectedCategories = signal<Set<Category>>(new Set());
  readonly searchTerm = signal('');
  readonly budget = signal('all');
  readonly serviceOnly = signal(false);
  private readonly cartQuantities = signal(new Map<string, number>());
  private readonly pendingQuantities = new Map<string, number>();
  private backendCart?: BackendCart;
  readonly cartBusy = signal(false);
  readonly cartSyncError = signal('');
  readonly apiAvailable = signal(false);
  readonly isBrowser = IS_BROWSER;

  readonly paymentConfig = signal<PaymentConfig>({ razorpay: { enabled: false } });

  constructor() {
    this.loadCatalogue();
    if (!IS_BROWSER) {
      // Prerendering: only the public catalogue is needed. Carts and payments belong to visitors.
      return;
    }
    this.restoreBackendCart();
    this.loadPaymentConfig();

    // A prerendered page starts from the catalogue captured at build time (so the page does not
    // flash or jump). Prices and stock can have changed since, so reload them once the page is
    // interactive.
    if (!inject(TransferState).isEmpty) {
      inject(ApplicationRef)
        .whenStable()
        .then(() => this.refreshProducts(true));
    }
  }

  readonly filteredProducts = computed(() => {
    const categories = this.selectedCategories();
    const query = this.searchTerm().trim().toLowerCase();
    const budget = this.budget();
    const serviceOnly = this.serviceOnly();

    return this.products().filter((product) => {
      const categoryMatches = categories.size === 0 || categories.has(product.category);
      const serviceMatches = !serviceOnly || product.services.length > 0;
      const budgetMatches =
        budget === 'all' ||
        (budget === 'under50000' && product.price < 50000) ||
        (budget === '50000to100000' && product.price >= 50000 && product.price <= 100000) ||
        (budget === 'above100000' && product.price > 100000);
      const searchable = [
        product.name,
        product.category,
        product.useCase,
        product.description,
        ...product.specs,
        ...product.services,
      ]
        .join(' ')
        .toLowerCase();

      return (
        categoryMatches && serviceMatches && budgetMatches && (!query || searchable.includes(query))
      );
    });
  });

  readonly selectedProducts = computed(() =>
    this.products().filter((product) => this.cartQuantities().has(product.id)),
  );

  readonly cartCount = computed(() =>
    this.selectedProducts().reduce((count, product) => count + this.cartQuantity(product.id), 0),
  );

  readonly cartTotal = computed(() =>
    this.selectedProducts().reduce(
      (total, product) => total + product.price * this.cartQuantity(product.id),
      0,
    ),
  );

  readonly resultTitle = computed(() => {
    const selected = this.selectedCategories();
    if (selected.size === 0) {
      return 'Featured products';
    }

    return this.categories()
      .filter((category) => selected.has(category.id))
      .map((category) => category.label)
      .join(' + ');
  });

  toggleCategory(category: Category): void {
    const next = new Set(this.selectedCategories());
    if (next.has(category)) {
      next.delete(category);
    } else {
      next.add(category);
    }
    this.selectedCategories.set(next);
  }

  clearCategories(): void {
    this.selectedCategories.set(new Set());
  }

  isCategorySelected(category: Category): boolean {
    return this.selectedCategories().has(category);
  }

  cartQuantity(productId: string): number {
    return this.cartQuantities().get(productId) ?? 0;
  }

  isSelected(product: Product): boolean {
    return this.cartQuantity(product.id) > 0;
  }

  setCartQuantity(product: Product, quantity: number): void {
    const current = this.cartQuantity(product.id);
    if (
      this.cartBusy() ||
      !Number.isInteger(quantity) ||
      quantity < 0 ||
      quantity === current ||
      (quantity > current && quantity > product.stock)
    ) {
      return;
    }

    this.pendingQuantities.set(product.id, quantity);
    this.updateCartQuantities(this.cartQuantities());
    this.cartBusy.set(true);
    this.cartSyncError.set('');
    this.ensureBackendCart()
      .pipe(
        timeout(8000),
        switchMap((initialCart) => {
          let cart = initialCart;
          return from([...this.pendingQuantities]).pipe(
            concatMap(([productId, requested]) =>
              this.writeCartQuantity(cart, productId, requested).pipe(
                timeout(8000),
                tap((updated) => {
                  cart = updated;
                  this.pendingQuantities.delete(productId);
                  this.applyBackendCart(updated);
                }),
              ),
            ),
          );
        }),
        finalize(() => this.cartBusy.set(false)),
      )
      .subscribe({
        error: () => {
          // Reload the server snapshot before retrying an update with an unknown outcome.
          this.backendCart = undefined;
          this.cartSyncError.set('Cart changes are on this page. Your next cart change will retry syncing.');
        },
      });
  }

  private loadCatalogue(): void {
    this.http.get<CategoryOption[]>(`${this.api}/api/categories`).subscribe({
      next: (categories) => {
        if (Array.isArray(categories) && categories.length > 0) {
          this.categories.set(categories);
        }
      },
      error: () => undefined,
    });

    this.refreshProducts();
  }

  /**
   * Loads the live catalogue. Fallback demo products are shown only while the API is
   * unreachable; a reachable API with an empty catalogue shows an empty catalogue.
   */
  refreshProducts(live = false): void {
    this.http
      .get<Product[] | null>(`${this.api}/api/products`, live ? { transferCache: false } : {})
      .subscribe({
        next: (products) => {
          this.apiAvailable.set(true);
          this.products.set(Array.isArray(products) ? products : []);
        },
        error: () => undefined,
      });
  }

  /**
   * Submits the order. The idempotency key makes a retried or double-clicked submission return
   * the first order instead of reserving stock twice. Signed-in customers' orders are linked to
   * their account.
   */
  placeOrder(
    customerName: string,
    customerEmail: string,
    paymentMethod: string,
    idempotencyKey: string,
    checkoutDetails: CheckoutDetails,
  ) {
    const payload: OrderPayload = {
      customerName,
      customerEmail,
      paymentMethod,
      checkoutDetails,
      expectedTotal: this.cartTotal(),
      items: this.selectedProducts().map((product) => ({
        productId: product.id,
        quantity: this.cartQuantity(product.id),
      })),
    };

    return defer(() => {
      this.cartBusy.set(true);
      return this.http.post<OrderResult>(`${this.api}/api/orders`, payload, {
        headers: new HttpHeaders({ ...this.auth.authHeaders(), 'Idempotency-Key': idempotencyKey }),
      });
    }).pipe(finalize(() => this.cartBusy.set(false)));
  }

  createServiceRequest(payload: ServiceRequestPayload) {
    return this.http.post<ServiceRequestResult>(`${this.api}/api/service-requests`, payload, {
      headers: new HttpHeaders(this.auth.authHeaders()),
    });
  }

  /** One product, from the loaded catalogue when present, otherwise from the API. */
  productById(id: string) {
    return this.http.get<Product>(`${this.api}/api/products/${encodeURIComponent(id)}`);
  }

  verifyRazorpayPayment(payload: RazorpayVerifyPayload) {
    return this.http.post<Pick<OrderResult, 'id' | 'paymentStatus'>>(`${this.api}/api/payments/razorpay/verify`, payload);
  }

  reconcileRazorpayPayment(orderId: number, paymentId: string) {
    return this.http.post<OrderResult>(`${this.api}/api/admin/orders/${orderId}/payment-reconcile`, {
      paymentId,
    }, { headers: this.adminHeaders() });
  }

  checkoutProfile() {
    return this.http.get<CheckoutDetails | null>(`${this.api}/api/me/checkout-profile`, {
      headers: new HttpHeaders(this.auth.authHeaders()),
    });
  }

  saveCheckoutProfile(details: CheckoutDetails) {
    return this.http.put<CheckoutDetails>(`${this.api}/api/me/checkout-profile`, details, {
      headers: new HttpHeaders(this.auth.authHeaders()),
    });
  }

  removeCheckoutProfile() {
    return this.http.delete<void>(`${this.api}/api/me/checkout-profile`, {
      headers: new HttpHeaders(this.auth.authHeaders()),
    });
  }

  /** Orders and service tickets of the signed-in customer (needs Google sign-in). */
  myOrders() {
    return this.http.get<OrderResult[]>(`${this.api}/api/me/orders`, {
      headers: new HttpHeaders(this.auth.authHeaders()),
    });
  }

  myServiceRequests() {
    return this.http.get<ServiceRequestResult[]>(`${this.api}/api/me/service-requests`, {
      headers: new HttpHeaders(this.auth.authHeaders()),
    });
  }

  private loadPaymentConfig(): void {
    this.http.get<PaymentConfig>(`${this.api}/api/payments/config`).subscribe({
      next: (config) => this.paymentConfig.set(config),
      error: () => undefined,
    });
  }

  saveProduct(payload: ProductInput, existingId?: string) {
    const request = existingId
      ? this.http.put<Product>(`${this.api}/api/admin/products/${encodeURIComponent(existingId)}`, payload, {
          headers: this.adminHeaders(),
        })
      : this.http.post<Product>(`${this.api}/api/admin/products`, payload, {
          headers: this.adminHeaders(),
        });

    return request;
  }

  lookupProduct(params: ProductLookup) {
    return this.http.get<ProductCatalogDraft>(`${this.api}/api/admin/products/lookup`, {
      params,
      headers: this.adminHeaders(),
    });
  }

  searchProductModel(model: string) {
    return this.http.get<{ matches: ProductCatalogDraft[]; suggestion?: string }>(
      `${this.api}/api/admin/products/model-search`, { params: { model }, headers: this.adminHeaders() },
    );
  }

  deleteProduct(id: string) {
    return this.http.delete<void>(`${this.api}/api/admin/products/${encodeURIComponent(id)}`, {
      headers: this.adminHeaders(),
    });
  }

  removeLocalProduct(id: string): void {
    this.products.update((products) => products.filter((product) => product.id !== id));
  }

  monthlyInventory(month: string) {
    return this.http.get<MonthlyInventory>(`${this.api}/api/admin/inventory/monthly`, {
      params: { month },
      headers: this.adminHeaders(),
    });
  }

  upsertLocalProduct(product: Product): void {
    const products = this.products();
    const index = products.findIndex((item) => item.id === product.id);
    if (index === -1) {
      this.products.set([...products, product]);
      return;
    }

    this.products.set(products.map((item) => (item.id === product.id ? product : item)));
  }

  adminOrders() {
    return this.http.get<OrderResult[]>(`${this.api}/api/admin/orders`, {
      headers: this.adminHeaders(),
    });
  }

  updateOrderStatus(id: number, status: string) {
    return this.http.put<OrderResult>(
      `${this.api}/api/admin/orders/${id}/status`,
      { status },
      { headers: this.adminHeaders() },
    );
  }

  updateOrderPaymentStatus(id: number, status: string) {
    return this.http.put<OrderResult>(
      `${this.api}/api/admin/orders/${id}/payment-status`,
      {
        status,
      },
      { headers: this.adminHeaders() },
    );
  }

  updateOrderPaymentDetails(id: number, payload: PaymentDetailsPayload) {
    return this.http.put<OrderResult>(
      `${this.api}/api/admin/orders/${id}/payment-details`,
      payload,
      { headers: this.adminHeaders() },
    );
  }

  orderRefunds(id: number) {
    return this.http.get<RefundRecord[]>(`${this.api}/api/admin/orders/${id}/refunds`, {
      headers: this.adminHeaders(),
    });
  }

  /** Refunds a Razorpay payment through the API (admin only). Moves real money with live keys. */
  refundOrder(id: number, payload: RefundPayload) {
    return this.http.post<RefundResponse>(`${this.api}/api/admin/orders/${id}/refunds`, payload, {
      headers: this.adminHeaders(),
    });
  }

  updateOrderFulfillmentStatus(id: number, status: string) {
    return this.http.put<OrderResult>(
      `${this.api}/api/admin/orders/${id}/fulfillment-status`,
      { status },
      { headers: this.adminHeaders() },
    );
  }

  updateOrderFulfillmentDetails(id: number, payload: FulfillmentDetailsPayload) {
    return this.http.put<OrderResult>(
      `${this.api}/api/admin/orders/${id}/fulfillment-details`,
      payload,
      { headers: this.adminHeaders() },
    );
  }

  adminServiceRequests() {
    return this.http.get<ServiceRequestResult[]>(`${this.api}/api/admin/service-requests`, {
      headers: this.adminHeaders(),
    });
  }

  updateServiceRequestStatus(id: number, status: string) {
    return this.http.put<ServiceRequestResult>(
      `${this.api}/api/admin/service-requests/${id}/status`,
      { status },
      { headers: this.adminHeaders() },
    );
  }

  adminUsers() {
    return this.http.get<AdminUser[]>(`${this.api}/api/admin/users`, {
      headers: this.adminHeaders(),
    });
  }

  updateUserRole(id: number, role: UserRole) {
    return this.http.put<AdminUser>(
      `${this.api}/api/admin/users/${id}/role`,
      { role },
      { headers: this.adminHeaders() },
    );
  }

  clearCart(): void {
    this.pendingQuantities.clear();
    this.cartQuantities.set(new Map());
    this.backendCart = undefined;
    this.cartSyncError.set('');
    browserLocal.removeItem(CART_ID_KEY);
  }

  private writeCartQuantity(cart: BackendCart, productId: string, quantity: number) {
    const itemsUrl = `${this.api}/api/carts/${cart.id}/items`;
    const itemUrl = `${itemsUrl}/${encodeURIComponent(productId)}`;
    const options = { headers: this.cartHeaders() };
    const item = cart.items.find((entry) => entry.productId === productId);
    if (quantity === (item?.quantity ?? 0)) {
      return of(cart);
    }
    if (quantity === 0) {
      return this.http.delete<BackendCart>(itemUrl, options);
    }
    if (item) {
      return this.http.put<BackendCart>(itemUrl, { quantity }, options);
    }
    return this.http.post<BackendCart>(itemsUrl, { productId, quantity }, options);
  }

  private ensureBackendCart() {
    if (this.backendCart) {
      return of(this.backendCart);
    }
    const savedCartId = browserLocal.getItem(CART_ID_KEY);
    return (savedCartId
      ? this.loadBackendCart(savedCartId).pipe(
          catchError((error: HttpErrorResponse) =>
            error.status === 404 || error.status === 400
              ? this.createBackendCart()
              : throwError(() => error),
          ),
        )
      : this.createBackendCart()
    ).pipe(tap((cart) => this.applyBackendCart(cart)));
  }

  private createBackendCart() {
    return this.http.post<BackendCart>(
      `${this.api}/api/carts`,
      { sessionId: this.sessionId() },
      { headers: new HttpHeaders(this.auth.authHeaders()) },
    );
  }

  private loadBackendCart(id: string) {
    return this.http.get<BackendCart>(`${this.api}/api/carts/${id}`, {
      headers: this.cartHeaders(),
    });
  }

  private applyBackendCart(cart: BackendCart): void {
    this.backendCart = cart;
    browserLocal.setItem(CART_ID_KEY, String(cart.id));
    this.updateCartQuantities(new Map(cart.items.map((item) => [item.productId, item.quantity])));
  }

  private updateCartQuantities(base: Map<string, number>): void {
    const quantities = new Map(base);
    for (const [productId, quantity] of this.pendingQuantities) {
      if (quantity > 0) {
        quantities.set(productId, quantity);
      } else {
        quantities.delete(productId);
      }
    }
    this.cartQuantities.set(quantities);
  }

  private restoreBackendCart(): void {
    const savedCartId = browserLocal.getItem(CART_ID_KEY);
    if (!savedCartId) {
      return;
    }
    this.cartBusy.set(true);
    this.loadBackendCart(savedCartId)
      .pipe(timeout(8000), finalize(() => this.cartBusy.set(false)))
      .subscribe({
        next: (cart) => this.applyBackendCart(cart),
        error: (error: HttpErrorResponse) => {
          if (error.status === 404 || error.status === 400) {
            browserLocal.removeItem(CART_ID_KEY);
          }
        },
      });
  }

  /** The private cart session: only this browser can read or change its server cart. */
  private cartHeaders(): HttpHeaders {
    return new HttpHeaders({ 'X-Cart-Session': this.sessionId() });
  }

  private sessionId(): string {
    const saved = browserLocal.getItem(SESSION_ID_KEY);
    if (saved && saved.length >= 16) {
      return saved;
    }

    const generated = `mms-${randomId()}`;
    browserLocal.setItem(SESSION_ID_KEY, generated);
    return generated;
  }

  adminHeaders(): HttpHeaders {
    return new HttpHeaders(this.auth.authHeaders());
  }
}

/** Unguessable random id (cart sessions, idempotency keys). */
export function randomId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('');
}
