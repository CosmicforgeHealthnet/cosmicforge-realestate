part of 'main.dart';

class DeliveryHistory extends StatefulWidget {
  const DeliveryHistory(this.sdk, this.go, {required this.can, super.key});
  final ManagerClient sdk;
  final ValueChanged<int> go;
  final bool Function(String) can;
  @override
  State<DeliveryHistory> createState() => _DeliveryHistoryState();
}

class _DeliveryHistoryState extends State<DeliveryHistory> {
  static const topics = {
    "manager.mandate_updated": "Management authority changed",
    "manager.report_due": "Report due",
    "manager.handover_opened": "Handover started",
    "manager.privacy_request_updated": "Privacy request updated",
  };
  static const reasons = {
    "CHANNEL_DISABLED": "Email is off in your preferences.",
    "QUIET_HOURS": "Paused during quiet hours.",
    "RETRY": "Delivery will be retried.",
    "NOT_ACCEPTED": "The email service did not accept this message.",
    "DELIVERY_FAILED": "The email service reported a delivery failure.",
  };
  String filter = '';
  final pages = <String>[];
  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      Text(
        'Personal email history',
        style: Theme.of(context).textTheme.titleLarge,
      ),
      const Text(
        'These updates follow your account across workspaces. Sent emails still await delivery confirmation.',
      ),
      const SizedBox(height: 12),
      DropdownButtonFormField<String>(
        initialValue: filter,
        isExpanded: true,
        decoration: const InputDecoration(labelText: 'Delivery status'),
        items: [
          for (final s in [
            '',
            'QUEUED',
            'SENT',
            'DELIVERED',
            'SUPPRESSED',
            'FAILED',
          ])
            DropdownMenuItem(
              value: s,
              child: Text(s.isEmpty ? 'All statuses' : title(s)),
            ),
        ],
        onChanged: (s) => setState(() {
          filter = s ?? '';
          pages.clear();
        }),
      ),
      Load(
        key: ValueKey((filter, pages.length)),
        () => widget.sdk.p146(
          query: P146Query({
            'limit': 20,
            if (pages.isNotEmpty) 'cursor': pages.last,
            if (filter.isNotEmpty) 'delivery_state': filter,
          }),
        ),
        (d) => Column(
          children: [
            records(
              d.items.map(
                (x) => ExpansionTile(
                  key: ValueKey(x.id),
                  title: Text(topics[x.template_key] ?? 'Account update'),
                  subtitle: Text('${title(x.state)} · ${when(x.created_at)}'),
                  expandedCrossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    if (x.reason_code != null)
                      Text(reasons[x.reason_code] ?? title(x.reason_code!)),
                    if (x.state == 'QUEUED' && x.next_attempt_at != null)
                      Text('Next check · ${when(x.next_attempt_at!)}'),
                    Text('Attempts · ${x.attempts}'),
                    Text('Last update · ${when(x.updated_at)}'),
                    SelectableText('Reference · ${x.notification_id ?? x.id}'),
                    if (x.template_key == 'manager.mandate_updated' ||
                        x.template_key == 'manager.handover_opened' &&
                            widget.can('mandate.respond'))
                      TextButton(
                        onPressed: () => widget.go(1),
                        child: const Text('Open portfolio'),
                      ),
                    if (x.template_key == 'manager.privacy_request_updated' ||
                        x.template_key == 'manager.report_due' &&
                            widget.can('report.submit'))
                      TextButton(
                        onPressed: () => widget.go(4),
                        child: Text(
                          x.template_key == 'manager.report_due'
                              ? 'Find reports under More'
                              : 'Find settings under More',
                        ),
                      ),
                  ],
                ),
              ),
            ),
            if (pages.isNotEmpty || d.next_cursor != null)
              Wrap(
                crossAxisAlignment: WrapCrossAlignment.center,
                children: [
                  TextButton(
                    onPressed: pages.isEmpty
                        ? null
                        : () => setState(() => pages.removeLast()),
                    child: const Text('Newer emails'),
                  ),
                  Text('Page ${pages.length + 1}'),
                  TextButton(
                    onPressed: d.next_cursor == null
                        ? null
                        : () => setState(() => pages.add(d.next_cursor!)),
                    child: const Text('Older emails'),
                  ),
                ],
              ),
          ],
        ),
      ),
    ],
  );
}
