import { Component, input } from '@angular/core';
import { CheckoutAddress, CheckoutDetails } from './checkout-details';

@Component({
  selector: 'mms-checkout-details-summary',
  templateUrl: './checkout-details-summary.html',
})
export class CheckoutDetailsSummary {
  readonly details = input.required<CheckoutDetails>();

  formatAddress(address: CheckoutAddress): string {
    return [address.line1, address.line2, address.city, address.state, address.pinCode]
      .filter(Boolean)
      .join(', ');
  }
}
