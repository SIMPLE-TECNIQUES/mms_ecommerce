export interface CheckoutAddress {
  line1: string;
  line2?: string;
  city: string;
  state: string;
  pinCode: string;
}

export interface CheckoutBilling {
  address: CheckoutAddress;
  businessName?: string;
  gstin?: string;
}

export interface CheckoutDetails {
  mode: 'delivery' | 'pickup';
  recipientName: string;
  phone: string;
  address?: CheckoutAddress;
  landmark?: string;
  deliveryInstructions?: string;
  billing?: CheckoutBilling;
}

function addressDraft(address?: CheckoutAddress): CheckoutAddress {
  return { line1: '', line2: '', city: '', state: '', pinCode: '', ...address };
}

export class CheckoutDraft {
  mode: CheckoutDetails['mode'];
  recipientName: string;
  phone: string;
  address: CheckoutAddress;
  landmark: string;
  deliveryInstructions: string;
  includeBilling: boolean;
  billing: CheckoutBilling;

  constructor(details?: CheckoutDetails | null, accountName = '') {
    this.mode = details?.mode ?? 'delivery';
    this.recipientName = details?.recipientName ?? accountName;
    this.phone = details?.phone ?? '';
    this.address = addressDraft(details?.address);
    this.landmark = details?.landmark ?? '';
    this.deliveryInstructions = details?.deliveryInstructions ?? '';
    this.includeBilling = !!details?.billing;
    this.billing = {
      address: addressDraft(details?.billing?.address),
      businessName: details?.billing?.businessName ?? '',
      gstin: details?.billing?.gstin ?? '',
    };
  }

  toDetails(): CheckoutDetails {
    return {
      mode: this.mode,
      recipientName: this.recipientName.trim(),
      phone: this.phone.trim(),
      ...(this.mode === 'delivery' && {
        address: { ...this.address },
        landmark: this.landmark.trim(),
        deliveryInstructions: this.deliveryInstructions.trim(),
      }),
      ...(this.includeBilling && {
        billing: { ...this.billing, address: { ...this.billing.address } },
      }),
    };
  }
}
