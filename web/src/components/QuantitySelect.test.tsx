import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { renderApp } from '../test/utils';
import { QuantitySelect } from './QuantitySelect';

describe('QuantitySelect', () => {
  it('picks 1–10 from the dropdown', async () => {
    const onChange = vi.fn();
    renderApp(<QuantitySelect value={2} onChange={onChange} label="Quantity of Tea" />);
    await userEvent.click(screen.getByRole('combobox', { name: 'Quantity of Tea' }));
    await userEvent.click(await screen.findByRole('option', { name: '7' }));
    expect(onChange).toHaveBeenLastCalledWith(7);
  });

  it('switches to a number field for larger quantities', async () => {
    const onChange = vi.fn();
    renderApp(<QuantitySelect value={2} onChange={onChange} label="Quantity of Tea" />);
    await userEvent.click(screen.getByRole('combobox', { name: 'Quantity of Tea' }));
    await userEvent.click(await screen.findByRole('option', { name: 'More…' }));

    const field = screen.getByRole('textbox', { name: 'Quantity of Tea' });
    expect(field).toHaveFocus();
    await userEvent.clear(field);
    await userEvent.type(field, '25');
    expect(onChange).toHaveBeenLastCalledWith(25);
    expect(onChange).not.toHaveBeenCalledWith(0);
  });

  it('starts as a number field when the quantity is above 10', () => {
    renderApp(<QuantitySelect value={15} onChange={() => {}} label="Quantity of Tea" />);
    expect(screen.getByRole('textbox', { name: 'Quantity of Tea' })).toHaveValue('15');
  });
});
