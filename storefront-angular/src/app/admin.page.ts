import { CurrencyPipe, DatePipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { ChangeDetectorRef, Component, OnInit, ViewEncapsulation, inject } from '@angular/core';
import { Observable, Subscription, finalize, map, tap } from 'rxjs';
import { FormsModule } from '@angular/forms';
import { describeApiError } from './api-config';
import { AuthService } from './auth.service';
import {
  AdminUser,
  CommerceState,
  FulfillmentDetailsPayload,
  OrderResult,
  PaymentDetailsPayload,
  Product,
  ProductCatalogDraft,
  ProductInput,
  ProductLookup,
  RefundRecord,
  ServiceRequestResult,
  UserRole,
} from './commerce-state.service';
import { SEO_GEO_REQUIREMENTS } from './seo.service';
import { AdminInventoryReport } from './admin-inventory-report';
import { CheckoutDetailsSummary } from './checkout-details-summary';

type AdminTab = 'overview' | 'products' | 'inventory' | 'orders' | 'services' | 'users' | 'seoGeo';

interface RefundForm {
  open: boolean;
  amount: number;
  reason: string;
  confirming: boolean;
  busy: boolean;
  message: string;
  error: string;
  history?: RefundRecord[];
}

@Component({
  selector: 'mms-operations',
  // Same global styling model as the root component (its admin rules used to live in app.css).
  encapsulation: ViewEncapsulation.None,
  imports: [CurrencyPipe, DatePipe, FormsModule, AdminInventoryReport, CheckoutDetailsSummary],
  styleUrl: './admin.page.css',
  templateUrl: './admin.page.html',
})
class AdminOperations implements OnInit {
  readonly store = inject(CommerceState);
  readonly auth = inject(AuthService);
  private readonly cdr = inject(ChangeDetectorRef);
  readonly userRoles: UserRole[] = ['customer', 'staff', 'admin'];
  readonly icons = ['laptop', 'camera', 'desktop', 'printer', 'plug', 'battery'];
  readonly orderStatuses = ['pending', 'confirmed', 'packed', 'shipped', 'completed', 'cancelled'];
  readonly paymentStatuses = ['pending', 'paid', 'failed', 'partially_refunded', 'refunded'];
  readonly fulfillmentStatuses = ['reserved', 'packed', 'shipped', 'delivered', 'cancelled'];
  readonly serviceStatuses = ['new', 'assigned', 'in_progress', 'waiting_customer', 'resolved', 'closed'];
  readonly openServiceStatuses = new Set(['new', 'assigned', 'in_progress', 'waiting_customer']);
  readonly activeFulfillmentStatuses = new Set(['reserved', 'packed', 'shipped']);
  readonly seoGeoRequirements = SEO_GEO_REQUIREMENTS;

  activeTab: AdminTab = 'overview';
  inventorySection: 'sales' | 'stock' = 'sales';
  editingId = '';
  stockConflict: { currentStock: number; stockVersion: number } | null = null;
  lookupBy: 'model' | 'barcode' | 'partNumber' = 'model';
  lookupModel = '';
  lookupSerialNumber = '';
  lookupMatches: ProductCatalogDraft[] = [];
  lookupBarcode = '';
  lookupBrand = '';
  lookupPartCode = '';
  lookupBusy = false;
  lookupError = '';
  lookupMessage = '';
  private lookupRequest?: Subscription;
  productToDelete: Product | null = null;
  deletingProduct = false;
  form: ProductInput = this.emptyProduct();
  specsText = '';
  servicesText = '';

  message = '';
  error = '';
  saving = false;
  orders: OrderResult[] = [];
  serviceRequests: ServiceRequestResult[] = [];
  ordersError = '';
  servicesError = '';
  loadingOrders = false;
  loadingServices = false;
  users: AdminUser[] = [];
  usersError = '';
  usersMessage = '';
  loadingUsers = false;
  paymentForms: Record<number, PaymentDetailsPayload> = {};
  reconciliationIDs: Record<number, string> = {};
  reconcilingOrders = new Set<number>();
  reconciliationMessages: Record<number, string> = {};
  fulfillmentForms: Record<number, FulfillmentDetailsPayload> = {};
  refundForms: Record<number, RefundForm> = {};

  /**
   * The app runs without zone.js, so fields changed in HTTP callbacks do not refresh the page by
   * themselves. Every admin request goes through track(), which asks Angular to re-render once the
   * response (or error) has been handled.
   */
  private track<T>(request: Observable<T>): Observable<T> {
    // finalize runs after the subscriber's own next/error handler, so the re-render also picks up
    // the fields that handler changed (a mark made before the handler can be used up too early).
    return request.pipe(
      tap({ next: () => this.cdr.markForCheck(), error: () => this.cdr.markForCheck() }),
      finalize(() => this.cdr.markForCheck()),
    );
  }

  ngOnInit(): void {
    this.loadOrders();
    this.loadServiceRequests();
  }

  setTab(tab: AdminTab): void {
    this.activeTab = tab;
    if (tab === 'users') {
      this.loadUsers();
    }
    if (tab === 'orders' || tab === 'overview') {
      this.loadOrders();
    }
    if (tab === 'services' || tab === 'overview') {
      this.loadServiceRequests();
    }
  }

  openInventory(section: 'sales' | 'stock'): void {
    this.inventorySection = section;
    this.setTab('inventory');
  }

  /** Paid (or completed) orders, net of refunds. */
  get totalSales(): number {
    return this.orders
      .filter(
        (order) =>
          order.paymentStatus === 'paid' ||
          order.paymentStatus === 'partially_refunded' ||
          (order.status === 'completed' && order.paymentStatus !== 'refunded'),
      )
      .reduce((total, order) => total + order.totalAmount - (order.refundedAmount || 0), 0);
  }

  get pendingPayments(): number {
    return this.pendingPaymentOrders.length;
  }

  get stockRiskProducts(): Product[] {
    return this.store
      .products()
      .filter((product) => product.stock <= 3)
      .sort((a, b) => a.stock - b.stock || a.name.localeCompare(b.name));
  }

  get openTickets(): number {
    return this.openServiceRequests.length;
  }

  get fulfillmentWorkload(): number {
    return this.orders.filter((order) => this.activeFulfillmentStatuses.has(order.fulfillmentStatus)).length;
  }

  get pendingPaymentValue(): number {
    return this.pendingPaymentOrders.reduce((total, order) => total + order.totalAmount, 0);
  }

  get reservedInventoryOrders(): number {
    return this.orders.filter((order) => order.inventoryReserved).length;
  }

  get pendingPaymentOrders(): OrderResult[] {
    return this.orders.filter((order) => order.paymentStatus === 'pending');
  }

  get openServiceRequests(): ServiceRequestResult[] {
    return this.serviceRequests.filter((request) => this.openServiceStatuses.has(request.status));
  }

  editProduct(product: Product): void {
    this.resetProductLookup();
    this.productToDelete = null;
    this.stockConflict = null;
    this.editingId = product.id;
    this.form = {
      catalog: product.catalog,
      id: product.id,
      name: product.name,
      category: product.category,
      useCase: product.useCase,
      price: product.price,
      stock: product.stock,
      stockVersion: product.stockVersion,
      icon: product.icon,
      badge: product.badge,
      description: product.description,
      specs: [...product.specs],
      services: [...product.services],
      imageUrl: product.imageUrl || '',
    };
    this.specsText = product.specs.join('\n');
    this.servicesText = product.services.join(', ');
    this.message = '';
    this.error = '';
  }

  newProduct(): void {
    this.resetProductLookup();
    this.productToDelete = null;
    this.stockConflict = null;
    this.editingId = '';
    this.form = this.emptyProduct();
    this.specsText = '';
    this.servicesText = '';
    this.message = '';
    this.error = '';
  }

  lookupProduct(): void {
    if (this.lookupBusy || this.saving || this.deletingProduct) return;
    const byModel = this.lookupBy === 'model';
    const model = this.lookupModel.trim();
    const identifier = this.lookupSerialNumber.trim().replace(/[\s-]+/g, '').toUpperCase();
    if (byModel && (!model || !identifier)) return;
    const query: ProductLookup = this.lookupBy === 'barcode'
      ? { gtin: this.lookupBarcode.trim() }
      : { brand: this.lookupBrand.trim(), partCode: this.lookupPartCode.trim() };
    this.lookupError = '';
    this.lookupMessage = '';
    this.lookupMatches = [];
    this.lookupBusy = true;
    // Compare locally so a device serial never leaves the lookup form.
    const request = byModel
      ? this.store.searchProductModel(model)
      : this.store.lookupProduct(query).pipe(map((draft) => ({ matches: [draft], suggestion: undefined })));
    this.lookupRequest = this.track(request).pipe(
      finalize(() => { this.lookupBusy = false; }),
    ).subscribe({
      next: ({ matches, suggestion }) => {
        const exactMatches = byModel
          ? matches.filter(({ catalog }) => [catalog.partCode, catalog.modelCode].some((code) =>
              code?.replace(/[\s-]+/g, '').toUpperCase() === identifier,
            ))
          : matches;
        if (exactMatches.length === 1 && !suggestion) {
          this.applyProductMatch(exactMatches[0]);
        } else {
          this.lookupMatches = exactMatches.length ? exactMatches : matches;
          this.lookupMessage = suggestion || (exactMatches.length
            ? 'Choose the matching colour and memory configuration.'
            : 'The serial number could not be matched to a public model code. Choose the variant that matches your device.');
        }
      },
      error: (error: unknown) => {
        this.lookupError = describeApiError(error, 'find the product');
      },
    });
  }

  applyProductMatch(draft: ProductCatalogDraft): void {
    const { catalog, name, useCase, description, imageUrl, specs } = draft;
    this.form = { ...this.form, catalog, name, useCase, description, imageUrl, specs };
    const category = this.store.categories().find(({ id, label }) =>
      id.toLowerCase() === useCase.toLowerCase() || label.toLowerCase() === useCase.toLowerCase(),
    );
    if (category && !this.editingId) this.form.category = category.id;
    this.specsText = specs.join('\n');
    this.lookupMatches = [];
    this.lookupMessage = 'Details loaded. Review the product and enter your selling price and stock.';
  }

  private resetProductLookup(): void {
    this.lookupRequest?.unsubscribe();
    this.lookupModel = '';
    this.lookupSerialNumber = '';
    this.lookupMatches = [];
    this.lookupBarcode = '';
    this.lookupBrand = '';
    this.lookupPartCode = '';
    this.lookupError = '';
    this.lookupMessage = '';
  }

  deleteProduct(product: Product): void {
    this.deletingProduct = true;
    this.message = '';
    this.error = '';
    this.track(this.store.deleteProduct(product.id)).subscribe({
      next: () => {
        this.store.removeLocalProduct(product.id);
        if (this.editingId === product.id) {
          this.newProduct();
        }
        this.productToDelete = null;
        this.deletingProduct = false;
        this.message = `${product.name} removed from the catalog.`;
      },
      error: (error: unknown) => {
        this.error = describeApiError(error, 'delete the product');
        this.deletingProduct = false;
      },
    });
  }

  save(): void {
    if (this.saving || this.deletingProduct || this.stockConflict || this.lookupBusy) return;
    this.message = '';
    this.error = '';
    if (!Number.isInteger(this.form.stock) || this.form.stock < 0) {
      this.error = 'Enter an available stock quantity of zero or more whole units.';
      return;
    }
    this.saving = true;

    const payload: ProductInput = {
      ...this.form,
      id: this.editingId,
      price: Number(this.form.price) || 0,
      specs: this.specsText.split(/\r?\n/).map((spec) => spec.trim()).filter(Boolean),
      services: this.csv(this.servicesText),
      imageUrl: (this.form.imageUrl || '').trim(),
    };

    this.track(this.store.saveProduct(payload, this.editingId)).subscribe({
      next: (product) => {
        this.store.upsertLocalProduct(product);
        this.editingId = product.id;
        this.form = { ...payload, id: product.id, stock: product.stock, stockVersion: product.stockVersion };
        this.message = `${product.name} saved.`;
        this.saving = false;
      },
      error: (error: unknown) => {
        if (error instanceof HttpErrorResponse && error.status === 409 &&
          Number.isInteger(error.error?.currentStock) && Number.isInteger(error.error?.stockVersion)) {
          this.stockConflict = { currentStock: error.error.currentStock, stockVersion: error.error.stockVersion };
        } else {
          this.error = describeApiError(error, 'save the product');
        }
        this.saving = false;
      },
    });
  }

  useCurrentStock(): void {
    if (!this.stockConflict) return;
    this.form.stock = this.stockConflict.currentStock;
    this.form.stockVersion = this.stockConflict.stockVersion;
    this.stockConflict = null;
  }

  loadOrders(): void {
    this.loadingOrders = true;
    this.ordersError = '';
    this.track(this.store.adminOrders()).subscribe({
      next: (orders) => {
        this.orders = orders;
        this.paymentForms = Object.fromEntries(
          orders.map((order) => [order.id, this.paymentDetailsFromOrder(order)]),
        );
        this.fulfillmentForms = Object.fromEntries(
          orders.map((order) => [order.id, this.detailsFromOrder(order)]),
        );
        this.loadingOrders = false;
      },
      error: (error: unknown) => {
        this.ordersError = describeApiError(error, 'load orders');
        this.loadingOrders = false;
      },
    });
  }

  updateOrderStatus(order: OrderResult, status: string): void {
    this.ordersError = '';
    this.track(this.store.updateOrderStatus(order.id, status)).subscribe({
      next: (updatedOrder) => {
        this.orders = this.orders.map((item) => (item.id === updatedOrder.id ? updatedOrder : item));
        // Cancelling returns reserved stock, so refresh product stock levels.
        this.store.refreshProducts();
      },
      error: (error: unknown) => {
        this.ordersError = describeApiError(error, 'update order status');
        this.resetOrderRow(order);
      },
    });
  }

  updatePaymentStatus(order: OrderResult, status: string): void {
    this.track(this.store.updateOrderPaymentStatus(order.id, status)).subscribe({
      next: (updatedOrder) => {
        this.orders = this.orders.map((item) => (item.id === updatedOrder.id ? updatedOrder : item));
      },
      error: (error: unknown) => {
        this.ordersError = describeApiError(error, 'update payment status');
        this.resetOrderRow(order);
      },
    });
  }

  updatePaymentDetails(order: OrderResult): void {
    const payload = this.paymentForms[order.id] ?? this.paymentDetailsFromOrder(order);
    this.track(this.store.updateOrderPaymentDetails(order.id, payload)).subscribe({
      next: (updatedOrder) => {
        this.orders = this.orders.map((item) => (item.id === updatedOrder.id ? updatedOrder : item));
        this.paymentForms[updatedOrder.id] = this.paymentDetailsFromOrder(updatedOrder);
      },
      error: (error: unknown) => {
        this.ordersError = describeApiError(error, 'update payment details');
      },
    });
  }

  reconcileRazorpayPayment(order: OrderResult): void {
    const paymentId = (this.reconciliationIDs[order.id] || '').trim();
    if (!paymentId || this.reconcilingOrders.has(order.id)) return;
    this.ordersError = '';
    this.reconciliationMessages[order.id] = '';
    this.reconcilingOrders.add(order.id);
    this.track(this.store.reconcileRazorpayPayment(order.id, paymentId)).pipe(
      finalize(() => {
        this.reconcilingOrders.delete(order.id);
        this.cdr.markForCheck();
      }),
    ).subscribe({
      next: (updated) => {
        this.replaceOrder(updated);
        this.reconciliationMessages[order.id] = 'Razorpay payment confirmed and reconciled.';
      },
      error: (error: unknown) => {
        this.ordersError = describeApiError(error, 'reconcile the payment');
      },
    });
  }

  paymentForm(order: OrderResult): PaymentDetailsPayload {
    if (!this.paymentForms[order.id]) {
      this.paymentForms[order.id] = this.paymentDetailsFromOrder(order);
    }

    return this.paymentForms[order.id];
  }

  updateFulfillmentStatus(order: OrderResult, status: string): void {
    this.ordersError = '';
    this.track(this.store.updateOrderFulfillmentStatus(order.id, status)).subscribe({
      next: (updatedOrder) => {
        this.orders = this.orders.map((item) => (item.id === updatedOrder.id ? updatedOrder : item));
        this.store.refreshProducts();
      },
      error: (error: unknown) => {
        this.ordersError = describeApiError(error, 'update fulfilment status');
        this.resetOrderRow(order);
      },
    });
  }

  updateFulfillmentDetails(order: OrderResult): void {
    const payload = this.fulfillmentForms[order.id] ?? this.detailsFromOrder(order);
    this.track(this.store.updateOrderFulfillmentDetails(order.id, payload)).subscribe({
      next: (updatedOrder) => {
        this.orders = this.orders.map((item) => (item.id === updatedOrder.id ? updatedOrder : item));
        this.fulfillmentForms[updatedOrder.id] = this.detailsFromOrder(updatedOrder);
      },
      error: (error: unknown) => {
        this.ordersError = describeApiError(error, 'update fulfilment details');
      },
    });
  }

  fulfillmentForm(order: OrderResult): FulfillmentDetailsPayload {
    if (!this.fulfillmentForms[order.id]) {
      this.fulfillmentForms[order.id] = this.detailsFromOrder(order);
    }

    return this.fulfillmentForms[order.id];
  }

  loadServiceRequests(): void {
    this.loadingServices = true;
    this.servicesError = '';
    this.track(this.store.adminServiceRequests()).subscribe({
      next: (requests) => {
        this.serviceRequests = requests;
        this.loadingServices = false;
      },
      error: (error: unknown) => {
        this.servicesError = describeApiError(error, 'load service tickets');
        this.loadingServices = false;
      },
    });
  }

  updateServiceStatus(request: ServiceRequestResult, status: string): void {
    this.track(this.store.updateServiceRequestStatus(request.id, status)).subscribe({
      next: (updatedRequest) => {
        this.serviceRequests = this.serviceRequests.map((item) =>
          item.id === updatedRequest.id ? updatedRequest : item,
        );
      },
      error: (error: unknown) => {
        this.servicesError = describeApiError(error, 'update the service ticket');
      },
    });
  }

  loadUsers(): void {
    this.loadingUsers = true;
    this.usersError = '';
    this.usersMessage = '';
    this.track(this.store.adminUsers()).subscribe({
      next: (users) => {
        this.users = users;
        this.loadingUsers = false;
      },
      error: (error: unknown) => {
        this.usersError = describeApiError(error, 'load users');
        this.loadingUsers = false;
      },
    });
  }

  updateUserRole(user: AdminUser, role: UserRole): void {
    this.usersError = '';
    this.usersMessage = '';
    this.track(this.store.updateUserRole(user.id, role)).subscribe({
      next: (updated) => {
        this.users = this.users.map((item) => (item.id === updated.id ? { ...item, ...updated } : item));
        this.usersMessage = `${updated.email} is now ${updated.role}.`;
        if (updated.email === this.auth.user()?.email) {
          this.auth.refreshSession();
        }
      },
      error: (error: unknown) => {
        this.usersError = describeApiError(error, 'change the role');
        this.loadUsers();
      },
    });
  }

  /** Razorpay refunds are possible for orders paid online that still have money left to return. */
  canRefundOnline(order: OrderResult): boolean {
    return (
      this.store.paymentConfig().razorpay.enabled &&
      order.paymentProvider === 'razorpay' &&
      !!order.transactionId &&
      (order.paymentStatus === 'paid' || order.paymentStatus === 'partially_refunded') &&
      this.refundableAmount(order) > 0
    );
  }

  refundableAmount(order: OrderResult): number {
    return Math.max(0, order.totalAmount - (order.refundedAmount || 0));
  }

  refundForm(order: OrderResult): RefundForm {
    if (!this.refundForms[order.id]) {
      this.refundForms[order.id] = {
        open: false,
        amount: this.refundableAmount(order),
        reason: '',
        confirming: false,
        busy: false,
        message: '',
        error: '',
      };
    }
    return this.refundForms[order.id];
  }

  toggleRefund(order: OrderResult): void {
    const form = this.refundForm(order);
    form.open = !form.open;
    form.confirming = false;
    form.error = '';
    form.message = '';
    form.amount = this.refundableAmount(order);
    if (form.open) {
      this.loadRefunds(order);
    }
  }

  loadRefunds(order: OrderResult): void {
    const form = this.refundForm(order);
    this.track(this.store.orderRefunds(order.id)).subscribe({
      next: (refunds) => (form.history = refunds),
      error: (error: unknown) => (form.error = describeApiError(error, 'load refunds')),
    });
  }

  /** First click asks for confirmation; the second sends the refund to Razorpay. */
  submitRefund(order: OrderResult): void {
    const form = this.refundForm(order);
    form.error = '';
    form.message = '';
    const amount = Math.floor(Number(form.amount) || 0);
    const remaining = this.refundableAmount(order);
    if (amount <= 0 || amount > remaining) {
      form.error = `Enter an amount between ₹1 and ₹${remaining}.`;
      form.confirming = false;
      return;
    }
    if (!form.confirming) {
      form.amount = amount;
      form.confirming = true;
      return;
    }

    form.busy = true;
    this.track(this.store.refundOrder(order.id, { amount, reason: form.reason.trim() })).subscribe({
      next: (response) => {
        form.busy = false;
        form.confirming = false;
        if (response.order) {
          this.replaceOrder(response.order);
        }
        form.message =
          response.message ||
          (response.refund.status === 'processed'
            ? `Refund of ₹${response.refund.amount} processed (${response.refund.gatewayRefundId}).`
            : `Refund of ₹${response.refund.amount} accepted by Razorpay (${response.refund.gatewayRefundId}). It usually reaches the customer in 5–7 working days.`);
        form.reason = '';
        this.loadRefunds(order);
      },
      error: (error: unknown) => {
        form.busy = false;
        form.confirming = false;
        form.error = describeApiError(error, 'refund the payment');
        this.loadRefunds(order);
        this.loadOrders();
      },
    });
  }

  refundStatusLabel(refund: RefundRecord): string {
    switch (refund.status) {
      case 'processed':
        return 'Processed';
      case 'pending':
        return 'With Razorpay';
      case 'failed':
        return 'Failed';
      default:
        return 'Waiting for Razorpay';
    }
  }

  private replaceOrder(updated: OrderResult): void {
    this.orders = this.orders.map((item) => (item.id === updated.id ? updated : item));
    this.paymentForms[updated.id] = this.paymentDetailsFromOrder(updated);
  }

  private orderRowVersions: Record<number, number> = {};

  orderRowKey(order: OrderResult): string {
    return `${order.id}-${this.orderRowVersions[order.id] ?? 0}`;
  }

  /** Re-renders an order row so its selects snap back to the saved values after a rejected change. */
  private resetOrderRow(order: OrderResult): void {
    this.orderRowVersions[order.id] = (this.orderRowVersions[order.id] ?? 0) + 1;
    this.orders = [...this.orders];
  }

  private emptyProduct(): ProductInput {
    return {
      id: '',
      name: '',
      category: 'laptops',
      useCase: '',
      price: 0,
      stock: 0,
      icon: 'laptop',
      badge: '',
      description: '',
      specs: [],
      services: [],
      imageUrl: '',
    };
  }

  private paymentDetailsFromOrder(order: OrderResult): PaymentDetailsPayload {
    return {
      paymentProvider: order.paymentProvider || '',
      paymentReference: order.paymentReference || '',
      transactionId: order.transactionId || '',
      settlementNotes: order.settlementNotes || '',
    };
  }

  private detailsFromOrder(order: OrderResult): FulfillmentDetailsPayload {
    return {
      invoiceNumber: order.invoiceNumber || '',
      trackingId: order.trackingId || '',
      serialNumbers: order.serialNumbers || '',
      assignedStaff: order.assignedStaff || '',
      fulfillmentNotes: order.fulfillmentNotes || '',
    };
  }

  private csv(value: string): string[] {
    return value
      .split(',')
      .map((item) => item.trim())
      .filter(Boolean);
  }

}

@Component({
 imports:[AdminOperations],
 template:`@if(auth.isStaff()){
 <mms-operations />
 } @else {
 <main class="page-main"><section class="access-gate">
 <h1>Admin access required</h1>
 <p>Open your profile and sign in with an authorized Google account. Only admins can edit products.</p>
 <a class="button secondary" href="/">Back to Online Store</a>
 </section></main>
 }`,
 styles:['.access-gate{max-width:540px;margin:8vh auto;padding:32px;border-radius:18px;background:white}.access-gate p{line-height:1.6;margin-bottom:24px}']
})
export class AdminPage {
 readonly auth=inject(AuthService);
 constructor(){this.auth.refreshSession()}
}
