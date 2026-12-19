import { CurrencyPipe } from '@angular/common';
import { HttpErrorResponse } from '@angular/common/http';
import { Component, DestroyRef, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { FormsModule, NgForm } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { describeApiError } from './api-config';
import { AuthService } from './auth.service';
import { CommerceState, OrderResult, RazorpayVerifyPayload, randomId } from './commerce-state.service';
import { RazorpayService } from './razorpay.service';
import { CheckoutDraft } from './checkout-details';
import { CheckoutFields } from './checkout-fields';

/**
 * Checkout. Page state lives in signals: the app runs without zone.js, so plain fields changed in
 * HTTP callbacks would not refresh the page.
 */
@Component({
  imports: [CurrencyPipe, FormsModule, RouterLink, CheckoutFields],
  templateUrl: './cart.page.html',
})
export class CartPage {
  readonly auth = inject(AuthService);
  readonly store = inject(CommerceState);
  private readonly razorpay = inject(RazorpayService);
  private readonly destroyRef = inject(DestroyRef);

  customerEmail = this.auth.user()?.email || '';
  readonly delivery = signal(new CheckoutDraft(null, this.auth.user()?.name));
  readonly loadingProfile = signal(false);
  paymentMethod = 'pay_later';
  readonly orderMessage = signal('');
  readonly orderError = signal('');
  readonly submitting = signal(false);
  /** An online-payment order whose Razorpay checkout was closed before paying. */
  readonly unpaidOrder = signal<OrderResult | undefined>(undefined);
  readonly pendingVerification = signal<RazorpayVerifyPayload | undefined>(undefined);

  // One idempotency key per checkout attempt: retries of the same basket reuse it, so a lost
  // response or a double click cannot create a second order.
  private checkoutKey = '';
  private checkoutKeyFor = '';

  useSavedDetails(form: NgForm): void {
    const token = this.auth.token();
    this.loadingProfile.set(true);
    this.orderError.set('');
    this.orderMessage.set('');
    this.store
      .checkoutProfile()
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (profile) => {
          this.loadingProfile.set(false);
          if (token !== this.auth.token()) return;
          if (profile) {
            form.resetForm();
            this.customerEmail = this.auth.user()?.email ?? '';
            this.delivery.set(new CheckoutDraft(profile));
            this.paymentMethod = 'pay_later';
            this.orderMessage.set('Saved checkout details loaded.');
          } else {
            this.orderError.set('Save your checkout details in My account first.');
          }
        },
        error: (error: unknown) => {
          this.loadingProfile.set(false);
          if (token === this.auth.token())
            this.orderError.set(describeApiError(error, 'load your saved checkout details'));
        },
      });
  }

  resetFulfillmentPayment(): void {
    if (
      (this.delivery().mode === 'delivery' && this.paymentMethod === 'card_terminal') ||
      (this.delivery().mode === 'pickup' && this.paymentMethod === 'cash_on_delivery')
    ) {
      this.paymentMethod = 'pay_later';
    }
  }

  placeOrder(form: NgForm): void {
    if (this.submitting() || this.store.cartBusy()) {
      return;
    }
    this.orderMessage.set('');
    this.orderError.set('');
    this.unpaidOrder.set(undefined);

    if (this.store.selectedProducts().length === 0) {
      this.orderError.set('Add at least one product before placing an order.');
      return;
    }

    if (form.invalid) {
      form.form.markAllAsTouched();
      this.orderError.set(
        'Complete the required checkout fields and check the email, mobile number and PIN code.',
      );
      return;
    }

    const details = this.delivery().toDetails();
    const name = details.recipientName;
    const user = this.auth.user();
    const email = (user?.provider === 'google' ? user.email : this.customerEmail).trim();
    const method = this.paymentMethod;
    const basket = [
      ...this.store
        .selectedProducts()
        .map((product) => [product.id, this.store.cartQuantity(product.id)]),
      email.toLowerCase(),
      method,
      details,
      this.store.cartTotal(),
    ];
    const basketKey = JSON.stringify(basket);
    if (basketKey !== this.checkoutKeyFor) {
      this.checkoutKey = randomId();
      this.checkoutKeyFor = basketKey;
    }

    this.submitting.set(true);
    this.store.placeOrder(name, email, method, this.checkoutKey, details).subscribe({
      next: (order) => {
        this.checkoutKey = '';
        this.checkoutKeyFor = '';
        this.store.clearCart();
        this.store.refreshProducts();
        form.resetForm();
        this.delivery.set(new CheckoutDraft(null, this.auth.user()?.name));
        this.customerEmail = this.auth.user()?.email ?? '';
        this.paymentMethod = 'pay_later';

        if (order.payment && order.paymentStatus !== 'paid') {
          void this.pay(order, { name, email });
          return;
        }

        this.orderMessage.set(
          order.paymentStatus === 'paid'
            ? `Order #${order.id} is placed and paid.`
            : `Order #${order.id} created successfully. Inventory is reserved while payment is ${order.paymentStatus}.`,
        );
        this.submitting.set(false);
      },
      error: (error: HttpErrorResponse) => {
        if (error.status === 409 && this.serverMessage(error).startsWith('this online order was cancelled')) {
          this.checkoutKeyFor = '';
          this.store.refreshProducts(true);
          this.orderError.set(this.serverMessage(error));
        } else if (error.status === 409 && this.serverMessage(error).startsWith('cart total changed')) {
          this.store.refreshProducts(true);
          this.orderError.set(
            'The cart total changed. Review the updated prices before placing your order.',
          );
        } else if (error.status === 409 && !this.serverMessage(error).includes('Idempotency')) {
          this.orderError.set(
            'Not enough stock is available for one or more selected products. Please remove that item or contact the store for availability.',
          );
        } else if (error.status === 0) {
          this.orderError.set(
            'The store system is not reachable right now. Your selected products are still saved in this browser.',
          );
        } else {
          this.orderError.set(describeApiError(error, 'place the order'));
        }
        this.submitting.set(false);
      },
    });
  }

  /** Opens Razorpay Checkout for an order and records the verified payment. */
  async pay(order: OrderResult, customer: { name: string; email: string }): Promise<void> {
    const payment = order.payment;
    if (!payment) {
      return;
    }

    this.submitting.set(true);
    this.orderError.set('');
    try {
      const result = await this.razorpay.openCheckout(payment, order.id, customer);
      if (result.outcome !== 'paid') {
        this.unpaidOrder.set(order);
        this.orderMessage.set(
          `Order #${order.id} is reserved, but the payment was not completed. Pay now to keep it — unpaid online orders are released after a short time.`,
        );
        this.submitting.set(false);
        return;
      }

      this.unpaidOrder.set(undefined);
      this.pendingVerification.set({
        orderId: order.id,
        razorpayOrderId: result.response.razorpay_order_id,
        razorpayPaymentId: result.response.razorpay_payment_id,
        razorpaySignature: result.response.razorpay_signature,
      });
      this.checkPayment();
    } catch {
      this.unpaidOrder.set(order);
      this.orderError.set(
        `Order #${order.id} is reserved, but Razorpay Checkout could not be opened. Check your connection and press "Pay now".`,
      );
      this.submitting.set(false);
    }
  }

  checkPayment(): void {
    const payment = this.pendingVerification();
    if (!payment) return;
    this.submitting.set(true);
    this.orderError.set('');
    this.orderMessage.set('');
    this.store.verifyRazorpayPayment(payment).subscribe({
      next: (result) => {
        this.pendingVerification.set(undefined);
        this.orderMessage.set(`Order #${result.id} payment status: ${result.paymentStatus.replaceAll('_', ' ')}.`);
        this.submitting.set(false);
      },
      error: (error: unknown) => {
        this.orderError.set(`${describeApiError(error, 'confirm the payment')} Use Check payment status or share payment ID ${payment.razorpayPaymentId} with the store.`);
        this.submitting.set(false);
      },
    });
  }

  retryPayment(): void {
    const order = this.unpaidOrder();
    if (order) {
      void this.pay(order, { name: order.customerName, email: order.customerEmail });
    }
  }

  private serverMessage(error: HttpErrorResponse): string {
    return typeof error.error === 'object' && error.error && typeof error.error.error === 'string'
      ? error.error.error
      : '';
  }
}
