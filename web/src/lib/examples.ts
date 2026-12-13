import { useState } from 'react';

// Example values for form placeholders; a different one each time a form opens.
export const EXAMPLES = {
  role: ['Family', 'Friends', 'Guests', 'Team', 'Clients', 'Read only', 'Editors', 'Students'],
  person: [
    ['anna', 'Anna Kowalska'], ['marco', 'Marco Rossi'], ['li', 'Li Wei'], ['sofia', 'Sofía García'],
    ['james', 'James Miller'], ['amara', 'Amara Okafor'], ['yuki', 'Yuki Tanaka'], ['lena', 'Lena Schmidt'],
  ],
  tag: ['Work', 'Holiday 2026', 'Taxes', 'Recipes', 'Important', 'To print', 'Kids', 'Receipts', 'Archive', 'Ideas'],
  smart: ['Unpaid invoices', 'Trip photos', 'Contracts to sign', 'School documents', 'Favourite recipes', 'Tax year 2026', 'Client drafts'],
  search: ['receipt', 'invoice', 'scan', 'draft', 'final', 'IMG_', 'report', 'contract'],
  drop: ['Wedding photos', 'Birthday party', 'Team offsite', 'Homework', 'Conference slides', 'Job applications', 'Family reunion', 'Holiday videos'],
  device: ['Laptop', 'Phone', 'Backup job', 'Work PC', 'Tablet', 'NAS', 'Desktop'],
  types: ['.pdf, image/*', 'image/*, video/*', '.docx, .pdf', '.zip', 'audio/*', '.jpg, .png, .heic'],
};

const pick = <T,>(xs: readonly T[]): T => xs[Math.floor(Math.random() * xs.length)];

// one example, fixed for the life of the component
export function useExample<T>(xs: readonly T[]): T {
  return useState(() => pick(xs))[0];
}
