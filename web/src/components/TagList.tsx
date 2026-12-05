import { Badge, Group } from '@mantine/core';

export function TagList({ tags }: { tags: string[] }) {
  if (tags.length === 0) return null;
  return (
    <Group gap={4}>
      {tags.map((t) => (
        <Badge key={t} variant="light" color="pamsSlate" tt="none">
          {t}
        </Badge>
      ))}
    </Group>
  );
}
