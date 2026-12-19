import { Routes } from '@angular/router';
import { HomePage } from './home.page';
import { ProductPage } from './product.page';
import { ServicesPage } from './services.page';

// Shopper pages load with the app. Cart, account and the staff dashboard are downloaded only
// when opened, which keeps the first page load small.
export const routes: Routes = [
  { path: '', component: HomePage },
  { path: 'services', component: ServicesPage },
  { path: 'products/:id', component: ProductPage },
  { path: 'cart', loadComponent: () => import('./cart.page').then((m) => m.CartPage) },
  { path: 'account', loadComponent: () => import('./account.page').then((m) => m.AccountPage) },
  { path: 'owner', loadComponent: () => import('./owner.page').then(m=>m.OwnerPage) },
  { path: 'business', data:{tracker:true}, loadComponent: () => import('./owner.page').then(m=>m.OwnerPage) },
  { path: 'admin', loadComponent: () => import('./admin.page').then((m) => m.AdminPage) },
  { path: '**', redirectTo: '' },
];
