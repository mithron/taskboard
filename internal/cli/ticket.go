package cli

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/tcarac/taskboard/internal/models"
)

func ticketCommands() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "ticket",
		Short: "Manage tickets",
	}

	var projectID, status, priority string
	listCmd := &cobra.Command{
		Use:   "list",
		Short: "List tickets",
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openStore()
			if err != nil {
				return err
			}
			tickets, err := store.ListTickets(models.TicketFilter{
				ProjectID: projectID,
				Status:    status,
				Priority:  priority,
			})
			if err != nil {
				return err
			}
			if len(tickets) == 0 {
				fmt.Println("No tickets found.")
				return nil
			}
			for _, t := range tickets {
				key := t.DisplayKey()
				fmt.Printf("[%s] %s - %s (%s, %s)\n", key, t.Title, t.Status, t.Priority, t.ID)
			}
			return nil
		},
	}
	listCmd.Flags().StringVar(&projectID, "project", "", "filter by project ID")
	listCmd.Flags().StringVar(&status, "status", "", "filter by status (todo|in_progress|done)")
	listCmd.Flags().StringVar(&priority, "priority", "", "filter by priority (urgent|high|medium|low)")

	var createProject, createPriority, createDue, createTeam string
	createCmd := &cobra.Command{
		Use:   "create",
		Short: "Create a new ticket",
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openStore()
			if err != nil {
				return err
			}
			title, _ := cmd.Flags().GetString("title")
			req := models.CreateTicketRequest{
				ProjectID: createProject,
				Title:     title,
				Priority:  createPriority,
			}
			if createDue != "" {
				req.DueDate = &createDue
			}
			if createTeam != "" {
				req.TeamID = &createTeam
			}
			t, err := store.CreateTicket(req)
			if err != nil {
				return err
			}
			fmt.Printf("Created ticket %s: %s (%s)\n", t.DisplayKey(), t.Title, t.ID)
			return nil
		},
	}
	createCmd.Flags().StringVar(&createProject, "project", "", "project ID (required)")
	createCmd.MarkFlagRequired("project")
	createCmd.Flags().String("title", "", "ticket title (required)")
	createCmd.MarkFlagRequired("title")
	createCmd.Flags().StringVar(&createPriority, "priority", "medium", "priority (urgent|high|medium|low)")
	createCmd.Flags().StringVar(&createDue, "due", "", "due date (YYYY-MM-DD)")
	createCmd.Flags().StringVar(&createTeam, "team", "", "team ID")

	var moveStatus string
	moveCmd := &cobra.Command{
		Use:   "move [id]",
		Short: "Move ticket to different status",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openStore()
			if err != nil {
				return err
			}
			t, err := store.MoveTicket(args[0], models.MoveTicketRequest{Status: moveStatus})
			if err != nil {
				return err
			}
			if t == nil {
				return fmt.Errorf("ticket not found")
			}
			fmt.Printf("Moved %s to %s\n", t.DisplayKey(), t.Status)
			return nil
		},
	}
	moveCmd.Flags().StringVar(&moveStatus, "status", "", "target status (required)")
	moveCmd.MarkFlagRequired("status")

	deleteCmd := &cobra.Command{
		Use:   "delete [id]",
		Short: "Delete a ticket",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openStore()
			if err != nil {
				return err
			}
			if err := store.DeleteTicket(args[0]); err != nil {
				return err
			}
			fmt.Println("Ticket deleted.")
			return nil
		},
	}

	historyCmd := &cobra.Command{
		Use:   "history [id]",
		Short: "Show change history and timestamps for a ticket",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openStore()
			if err != nil {
				return err
			}
			t, err := store.GetTicket(args[0])
			if err != nil {
				return err
			}
			if t == nil {
				return fmt.Errorf("ticket not found")
			}
			fmt.Printf("[%s] %s\n", t.DisplayKey(), t.Title)
			fmt.Printf("Created: %s\n", t.CreatedAt.Local().Format("2006-01-02 15:04:05"))
			fmt.Printf("Updated: %s\n", t.UpdatedAt.Local().Format("2006-01-02 15:04:05"))
			if len(t.History) == 0 {
				fmt.Println("No history recorded.")
				return nil
			}
			fmt.Println("\nHistory:")
			for _, ev := range t.History {
				ts := ev.CreatedAt.Local().Format("2006-01-02 15:04:05")
				switch ev.EventType {
				case "created":
					fmt.Printf("  %s  created (%s)\n", ts, ev.NewValue)
				case "moved":
					fmt.Printf("  %s  moved: %s -> %s\n", ts, ev.OldValue, ev.NewValue)
				case "subtask_added":
					fmt.Printf("  %s  subtask added: %s\n", ts, ev.NewValue)
				case "subtask_completed":
					fmt.Printf("  %s  subtask completed: %s\n", ts, ev.NewValue)
				case "subtask_reopened":
					fmt.Printf("  %s  subtask reopened: %s\n", ts, ev.NewValue)
				case "subtask_deleted":
					fmt.Printf("  %s  subtask deleted: %s\n", ts, ev.OldValue)
				default:
					if ev.Field == "description" {
						fmt.Printf("  %s  updated description\n", ts)
					} else {
						fmt.Printf("  %s  updated %s: %q -> %q\n", ts, ev.Field, ev.OldValue, ev.NewValue)
					}
				}
			}
			return nil
		},
	}

	cmd.AddCommand(listCmd, createCmd, moveCmd, deleteCmd, historyCmd)
	return cmd
}
