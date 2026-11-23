import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { notificationsApi, type CreateChannelRequest, type UpdateChannelRequest, type UpdatePreferenceRequest } from "@/lib/api/notifications";
import { toast } from "@/hooks/use-toast";

// ---- Channels ----

export function useChannels(orgId: string) {
  return useQuery({
    queryKey: ["organizations", orgId, "channels"],
    queryFn: () => notificationsApi.listChannels(orgId),
    enabled: !!orgId,
  });
}

export function useCreateChannel(orgId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (data: CreateChannelRequest) => notificationsApi.createChannel(orgId, data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["organizations", orgId, "channels"] });
      toast({ title: "Channel created" });
    },
    onError: (e: Error) => toast({ title: "Failed to create channel", description: e.message, variant: "destructive" }),
  });
}

export function useUpdateChannel(orgId: string, channelId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (data: UpdateChannelRequest) => notificationsApi.updateChannel(orgId, channelId, data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["organizations", orgId, "channels"] });
      toast({ title: "Channel updated" });
    },
    onError: (e: Error) => toast({ title: "Failed to update channel", description: e.message, variant: "destructive" }),
  });
}

export function useDeleteChannel(orgId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (channelId: string) => notificationsApi.deleteChannel(orgId, channelId),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["organizations", orgId, "channels"] });
      toast({ title: "Channel deleted" });
    },
    onError: (e: Error) => toast({ title: "Failed to delete channel", description: e.message, variant: "destructive" }),
  });
}

export function useTestChannel(orgId: string) {
  return useMutation({
    mutationFn: (channelId: string) => notificationsApi.testChannel(orgId, channelId),
    onSuccess: (data) => toast({ title: "Test message sent", description: data.message }),
    onError: (e: Error) => toast({ title: "Test failed", description: e.message, variant: "destructive" }),
  });
}

// ---- Notifications history ----

export function useNotifications(orgId: string) {
  return useQuery({
    queryKey: ["organizations", orgId, "notifications"],
    queryFn: () => notificationsApi.listNotifications(orgId, { limit: 50 }),
    enabled: !!orgId,
  });
}

// ---- Preferences ----

export function usePreferences(orgId: string) {
  return useQuery({
    queryKey: ["organizations", orgId, "preferences"],
    queryFn: () => notificationsApi.getPreferences(orgId),
    enabled: !!orgId,
  });
}

export function useUpdatePreference(orgId: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (data: UpdatePreferenceRequest) => notificationsApi.updatePreference(orgId, data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["organizations", orgId, "preferences"] });
      toast({ title: "Preference saved" });
    },
    onError: (e: Error) => toast({ title: "Failed to save preference", description: e.message, variant: "destructive" }),
  });
}
