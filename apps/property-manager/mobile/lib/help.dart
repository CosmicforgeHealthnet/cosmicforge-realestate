part of 'main.dart';

class GuideHelp extends StatefulWidget {
  const GuideHelp(this.steps, this.tab, {super.key});
  final List<Lesson> steps;
  final int tab;

  @override
  State<GuideHelp> createState() => _GuideHelpState();
}

class _GuideHelpState extends State<GuideHelp> {
  final search = TextEditingController();
  String filter = 'All topics';

  @override
  void dispose() {
    search.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final lessons = {for (final l in widget.steps) l.key: l};
    final words = search.text.toLowerCase().trim().split(RegExp(r'\s+'));
    final items =
        [
          ...helpArticles,
          for (final l in widget.steps)
            (
              lesson: l.key,
              title: l.name,
              body: l.text,
              recent: false,
              terms: '',
            ),
        ].where((a) {
          final l = lessons[a.lesson];
          if (l == null ||
              filter == "What's new" && !a.recent ||
              filter == 'This tab' && l.tab != widget.tab) {
            return false;
          }
          final text = [
            a.title,
            a.terms,
            a.body,
            l.name,
          ].join(' ').toLowerCase();
          return words.every(text.contains);
        }).toList();
    return Scaffold(
      appBar: AppBar(
        leading: const CloseButton(),
        title: const Text('Help centre'),
      ),
      body: SafeArea(
        child: ListView(
          keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
          padding: const EdgeInsets.all(16),
          children: [
            TextField(
              controller: search,
              onChanged: (_) => setState(() {}),
              maxLength: 100,
              autocorrect: false,
              enableSuggestions: false,
              decoration: const InputDecoration(
                prefixIcon: Icon(Icons.search),
                labelText: 'Search help',
                hintText: 'Try offline or visits',
                counterText: '',
              ),
            ),
            const SizedBox(height: 12),
            Wrap(
              spacing: 8,
              children: [
                for (final f in ['All topics', 'This tab', "What's new"])
                  ChoiceChip(
                    label: Text(f),
                    selected: filter == f,
                    onSelected: (_) => setState(() => filter = f),
                  ),
              ],
            ),
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 12),
              child: Semantics(
                liveRegion: true,
                child: Text(
                  items.length == 1 ? '1 topic' : '${items.length} topics',
                ),
              ),
            ),
            if (items.isEmpty) ...[
              const Text('No matching help for this workspace.'),
              TextButton(
                onPressed: () => setState(() {
                  search.clear();
                  filter = 'All topics';
                }),
                child: const Text('Clear filters'),
              ),
            ],
            for (final a in items)
              ExpansionTile(
                key: ValueKey(a.title),
                title: Text(a.title),
                tilePadding: EdgeInsets.zero,
                childrenPadding: const EdgeInsets.only(bottom: 16),
                expandedCrossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(a.body),
                  const SizedBox(height: 8),
                  OutlinedButton(
                    onPressed: () => Navigator.pop(context, a.lesson),
                    child: Text('Open guide · ${lessons[a.lesson]!.name}'),
                  ),
                ],
              ),
          ],
        ),
      ),
    );
  }
}
