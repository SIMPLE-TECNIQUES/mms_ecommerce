import { CurrencyPipe, DatePipe } from '@angular/common';
import { Component, OnInit, effect, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { describeApiError } from './api-config';
import { AuthService } from './auth.service';
import { CommerceState, OrderResult, ServiceRequestResult } from './commerce-state.service';
import { AccountCheckoutProfile } from './account-checkout-profile';
import { CheckoutDetailsSummary } from './checkout-details-summary';

/**
 * Customer order and service history (/account). The API only shows history to Google sign-ins,
 * because the quick name/email login does not prove the email address belongs to the visitor.
 */
@Component({
  imports: [CurrencyPipe, DatePipe, RouterLink, AccountCheckoutProfile, CheckoutDetailsSummary],
  templateUrl: './account.page.html',
  styleUrl: './account.page.css',
})
export class AccountPage implements OnInit {
  readonly auth = inject(AuthService);
  readonly store = inject(CommerceState);

  readonly orders = signal<OrderResult[]>([]);
  readonly tickets = signal<ServiceRequestResult[]>([]);
  readonly loading = signal(false);
  readonly error = signal('');
  readonly loaded = signal(false);

  constructor() {
    // Reload when the visitor signs in or out on this page.
    effect(() => {
      const user = this.auth.user();
      if (user?.provider === 'google') {
        this.load();
      } else {
        this.orders.set([]);
        this.tickets.set([]);
        this.loaded.set(false);
      }
    });
  }

  ngOnInit(): void {
    this.auth.refreshSession();
  }

  load(): void {
    this.loading.set(true);
    this.error.set('');
    let pending = 2;
    const done = () => {
      pending -= 1;
      if (pending === 0) {
        this.loading.set(false);
        this.loaded.set(true);
      }
    };

    this.store.myOrders().subscribe({
      next: (orders) => {
        this.orders.set(orders);
        done();
      },
      error: (error: unknown) => {
        this.error.set(describeApiError(error, 'load your orders'));
        done();
      },
    });
    this.store.myServiceRequests().subscribe({
      next: (tickets) => {
        this.tickets.set(tickets);
        done();
      },
      error: (error: unknown) => {
        this.error.set(describeApiError(error, 'load your service requests'));
        done();
      },
    });
  }

  /** Plain-language status for customers. */
  orderStatus(order: OrderResult): string {
    if (order.status === 'cancelled') {
      return 'Cancelled';
    }
    if (order.fulfillmentStatus === 'delivered' || order.status === 'completed') {
      return 'Delivered';
    }
    if (order.fulfillmentStatus === 'shipped' || order.status === 'shipped') {
      return order.trackingId ? `Shipped · tracking ${order.trackingId}` : 'Shipped';
    }
    if (order.fulfillmentStatus === 'packed' || order.status === 'packed') {
      return 'Packed';
    }
    if (order.status === 'confirmed') {
      return 'Confirmed';
    }
    return 'Received';
  }

  paymentLabel(order: OrderResult): string {
    switch (order.paymentStatus) {
      case 'paid':
        return 'Paid';
      case 'refunded':
        return 'Refunded';
      case 'partially_refunded':
        return order.refundedAmount
          ? `Partly refunded (₹${order.refundedAmount})`
          : 'Partly refunded';
      case 'failed':
        return 'Payment failed';
      default:
        switch (order.paymentMethod) {
          case 'razorpay': return 'Awaiting online payment';
          case 'cash_on_delivery': return 'Pay on delivery';
          case 'card_terminal': return 'Pay at the store';
          case 'upi': return 'UPI on confirmation';
          default: return 'Pay on confirmation';
        }
    }
  }

  ticketTitle(ticket: ServiceRequestResult): string {
    const firstLine = ticket.issueSummary.split('\n')[0] || 'Service request';
    return firstLine.replace(/^Service:\s*/, '');
  }

  ticketStatus(status: string): string {
    return status.replace(/_/g, ' ');
  }
}
