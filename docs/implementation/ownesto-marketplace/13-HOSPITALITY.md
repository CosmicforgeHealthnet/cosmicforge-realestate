# Short lets, hotels and resorts

**Finding.** Search with `check_in` and `check_out` returns only places that are open for all
nights, with the sum of the stay. Rooms of one hotel are separate places.

**Booking.** `POST /checkouts` fixes an exact price for a short time; the source holds the nights;
the customer pays. Two guests cannot get the same nights: the second is told, and a payment that
arrives after the end of the hold goes to reconciliation or back.

**Stay.** `GET /stays/{id}` shows the booking, rules, address when it is due, the folio and
requests. `POST /stays/{id}/requests` asks the host or hotel for service, a change of nights or
late departure. A change of price needs the guest's yes.

**Access.** Codes and keys for the time of the stay are under `/access`; a code ends with the
stay.

**After.** Refunds follow the policy the guest accepted, deposits and damage claims have a time to
answer, and a review is possible once, after the stay took place.

| | Private host | Company |
|---|---|---|
| Record | Owner booking | Hotel reservation with rooms and folio |
| Payment | Owner policy `SHORT_LET` | Shop quote of the hotel |
| Staff | The owner or their manager | The staff permissions of the hotel |
