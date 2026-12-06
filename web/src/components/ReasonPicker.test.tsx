import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { makeLine, makeProfile, makeTransaction, mockFetch, renderApp } from '../test/utils';
import { ShortModal } from './Delivery';
import { ReasonPicker } from './ReasonPicker';

describe('ReasonPicker', () => {
  it('picks a common reason in one tap', async () => {
    const onChange = vi.fn();
    renderApp(<ReasonPicker label="Why?" presets={['Out of stock', 'Customer left']} onChange={onChange} />);
    expect(screen.getByRole('radiogroup', { name: 'Why?' })).toBeInTheDocument();
    await userEvent.click(screen.getByRole('radio', { name: 'Customer left' }));
    expect(onChange).toHaveBeenLastCalledWith('Customer left');
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument();
  });

  it('falls back to typing under Other', async () => {
    const onChange = vi.fn();
    renderApp(<ReasonPicker label="Why?" presets={['Out of stock']} onChange={onChange} />);
    await userEvent.click(screen.getByRole('radio', { name: 'Other…' }));
    const field = screen.getByRole('textbox', { name: 'Why? (your own words)' });
    expect(field).toHaveFocus();
    await userEvent.type(field, 'Kitchen closed');
    expect(onChange).toHaveBeenLastCalledWith('Kitchen closed');
    // Back to a preset replaces the typed reason.
    await userEvent.click(screen.getByRole('radio', { name: 'Out of stock' }));
    expect(onChange).toHaveBeenLastCalledWith('Out of stock');
  });

  it('offers reasons typed before on this device', async () => {
    localStorage.setItem('pams.reasons.short', JSON.stringify(['Kitchen closed']));
    renderApp(<ReasonPicker label="Why?" presets={['Out of stock']} storageKey="short" onChange={() => {}} />);
    expect(screen.getByRole('radio', { name: 'Kitchen closed' })).toBeInTheDocument();
  });

  it('remembers a typed reason once it is saved', async () => {
    mockFetch({ 'POST /transactions/t1/lines/l1/short': () => ({ status: 200, body: makeTransaction() }) });
    const txn = makeTransaction({ lineItems: [makeLine({ lineId: 'l1', quantity: 2 })] });
    renderApp(<ShortModal txn={txn} line={txn.lineItems[0]} onClose={() => {}} />, {
      profile: makeProfile({ permissions: ['transactions:serve'] }),
    });
    await userEvent.click(screen.getByRole('radio', { name: 'Other…' }));
    await userEvent.type(screen.getByRole('textbox', { name: 'Why? (your own words)' }), 'Kitchen closed');
    await userEvent.click(screen.getByRole('button', { name: 'Send request' }));
    await waitFor(() => expect(JSON.parse(localStorage.getItem('pams.reasons.short') ?? '[]')).toEqual(['Kitchen closed']));
  });
});
