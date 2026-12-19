import { DOCUMENT } from '@angular/common';
import { Injectable, inject } from '@angular/core';
import { PaymentStart } from './commerce-state.service';

const CHECKOUT_SCRIPT = 'https://checkout.razorpay.com/v1/checkout.js';

export interface RazorpaySuccess {
  razorpay_payment_id: string;
  razorpay_order_id: string;
  razorpay_signature: string;
}

interface RazorpayOptions {
  key: string;
  amount: number;
  currency: string;
  name: string;
  description: string;
  order_id: string;
  prefill?: { name?: string; email?: string };
  notes?: Record<string, string>;
  theme?: { color: string };
  handler: (response: RazorpaySuccess) => void;
  modal?: { ondismiss?: () => void };
}

interface RazorpayInstance {
  open(): void;
  on(
    event: 'payment.failed',
    callback: (response: { error?: { description?: string } }) => void,
  ): void;
}

declare global {
  interface Window {
    Razorpay?: new (options: RazorpayOptions) => RazorpayInstance;
  }
}

export type CheckoutResult =
  | { outcome: 'paid'; response: RazorpaySuccess }
  | { outcome: 'dismissed' }
  | { outcome: 'failed'; reason: string };

/**
 * Opens Razorpay Standard Checkout for an order the API has already created. The API verifies
 * the returned signature; nothing here is trusted on its own.
 */
@Injectable({ providedIn: 'root' })
export class RazorpayService {
  private readonly document = inject(DOCUMENT);
  private scriptLoading: Promise<void> | undefined;

  async openCheckout(
    payment: PaymentStart,
    orderId: number,
    customer: { name: string; email: string },
  ): Promise<CheckoutResult> {
    await this.loadScript();
    const Razorpay = window.Razorpay;
    if (!Razorpay) {
      throw new Error('Razorpay Checkout did not load');
    }

    return new Promise<CheckoutResult>((resolve) => {
      let settled = false;
      const finish = (result: CheckoutResult) => {
        if (!settled) {
          settled = true;
          resolve(result);
        }
      };

      const checkout = new Razorpay({
        key: payment.keyId,
        amount: payment.amount,
        currency: payment.currency,
        name: payment.name,
        description: `Order #${orderId}`,
        order_id: payment.gatewayOrderId,
        prefill: { name: customer.name, email: customer.email },
        notes: { mms_order_id: String(orderId) },
        theme: { color: '#f59e0b' },
        handler: (response) => finish({ outcome: 'paid', response }),
        modal: { ondismiss: () => finish({ outcome: 'dismissed' }) },
      });
      // Razorpay keeps the modal open after a failed attempt so the customer can retry; the
      // failure is only final if they then close the modal.
      checkout.on('payment.failed', () => undefined);
      checkout.open();
    });
  }

  private loadScript(): Promise<void> {
    if (window.Razorpay) {
      return Promise.resolve();
    }
    if (this.scriptLoading) {
      return this.scriptLoading;
    }

    this.scriptLoading = new Promise<void>((resolve, reject) => {
      const script = this.document.createElement('script');
      script.src = CHECKOUT_SCRIPT;
      script.async = true;
      script.addEventListener('load', () => resolve(), { once: true });
      script.addEventListener(
        'error',
        () => {
          this.scriptLoading = undefined;
          reject(new Error('Razorpay Checkout could not be loaded'));
        },
        { once: true },
      );
      this.document.head.appendChild(script);
    });
    return this.scriptLoading;
  }
}
